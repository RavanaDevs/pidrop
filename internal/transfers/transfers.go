// Package transfers runs a drop through its states: created, uploading,
// ready, delivered, and the cancelled and expired side exits. It enforces
// size and disk limits and deletes files when their time is up.
package transfers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/oklog/ulid/v2"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/push"
)

const (
	maxTextBytes    = 64 << 10
	maxItems        = 500
	maxNameRunes    = 200
	historyWindow   = 7 * 24 * time.Hour // what the History screen shows
	listLimit       = 200
	progressSaveGap = 2 * time.Second
)

var (
	errGone         = apperr.New(http.StatusGone, "transfer_gone", "This transfer was cancelled or has expired.")
	errFilesDeleted = apperr.New(http.StatusGone, "files_deleted", "This file was already deleted from the PiDrop server.")
	errStillSending = apperr.New(http.StatusConflict, "still_uploading", "This file is still on its way.")
	errDiskFull     = apperr.New(http.StatusInsufficientStorage, "disk_full",
		"The PiDrop server is nearly out of space, so it can't take this right now.")
	errSelf     = apperr.BadRequest("Pick another device to send to.")
	errTooLong  = apperr.BadRequest("That text is too long. Send it as a file instead.")
	errNoItems  = apperr.BadRequest("Pick at least one file to send.")
	errTooMany  = apperr.BadRequest(fmt.Sprintf("Send at most %d files at a time.", maxItems))
	errNoTarget = apperr.New(http.StatusNotFound, "device_not_found", "That device isn't paired any more.")
	errAwaiting = apperr.New(http.StatusForbidden, "needs_accept", "Accept this drop first.")
)

// Config holds the limits and timings.
type Config struct {
	FilesDir         string
	Retention        time.Duration // files are deleted this long after Ready
	HistoryRetention time.Duration // rows are deleted this long after creation
	UploadIdle       time.Duration // unfinished uploads idle this long are cancelled
	MaxFile          int64
	MinFreePercent   float64
}

// Sender delivers WebSocket messages.
type Sender interface {
	Send(deviceIDs []string, typ string, data any)
}

// Service manages transfers.
type Service struct {
	DB        *db.DB
	Hub       Sender
	Cfg       Config
	Now       func() time.Time
	Log       *slog.Logger
	DiskUsage func(path string) (free, total uint64, err error)
	// Push notifies devices whose app is closed. May be nil.
	Push *push.Service

	mu    sync.Mutex
	refs  map[string]uploadRef // item id → its transfer, for progress events
	saved map[string]time.Time // item id → when progress was last written
}

type uploadRef struct{ transferID, from, to string }

// ItemView is a file as the API shows it.
type ItemView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Mime     string `json:"mime"`
	Size     int64  `json:"size"`
	Received int64  `json:"received"`
	Complete bool   `json:"complete"`
}

// View is a transfer as the API shows it.
type View struct {
	ID             string     `json:"id"`
	From           string     `json:"from"`
	To             string     `json:"to"`
	Kind           string     `json:"kind"`
	Text           string     `json:"text,omitempty"`
	Status         string     `json:"status"`
	NeedsAccept    bool       `json:"needsAccept"`
	TotalBytes     int64      `json:"totalBytes"`
	CreatedAt      int64      `json:"createdAt"`
	ReadyAt        int64      `json:"readyAt,omitempty"`
	DeliveredAt    int64      `json:"deliveredAt,omitempty"`
	ExpiresAt      int64      `json:"expiresAt"`
	FilesAvailable bool       `json:"filesAvailable"`
	CancelledBy    string     `json:"cancelledBy,omitempty"`
	Items          []ItemView `json:"items"`
}

// NewView builds the API view of a transfer.
func NewView(t *db.Transfer) View {
	v := View{
		ID: t.ID, From: t.From, To: t.To, Kind: t.Kind, Text: t.Text, Status: t.Status,
		NeedsAccept: t.NeedsAccept, TotalBytes: t.TotalBytes, CreatedAt: t.CreatedAt,
		ReadyAt: t.ReadyAt, DeliveredAt: t.DeliveredAt, ExpiresAt: t.ExpiresAt,
		FilesAvailable: t.Kind == "files" && t.FilesDeletedAt == 0 && t.Status != "cancelled",
		CancelledBy:    t.CancelledBy,
		Items:          make([]ItemView, 0, len(t.Items)),
	}
	for _, it := range t.Items {
		v.Items = append(v.Items, ItemView{
			ID: it.ID, Name: it.Filename, Mime: it.Mime, Size: it.Size,
			Received: it.Received, Complete: it.CompletedAt != 0,
		})
	}
	return v
}

func (s *Service) path(itemID string) string { return filepath.Join(s.Cfg.FilesDir, itemID) }

// NewItem describes a file the sender is about to upload.
type NewItem struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
}

// CreateRequest starts a drop: a list of files, or a piece of text.
type CreateRequest struct {
	To    string    `json:"to"`
	Kind  string    `json:"kind"` // files | text
	Text  string    `json:"text"`
	Items []NewItem `json:"items"`
}

// target checks that a drop can go to the device with id toID.
func (s *Service) target(ctx context.Context, from *db.Device, toID string) (*db.Device, error) {
	if toID == from.ID {
		return nil, errSelf
	}
	to, err := s.DB.Read().DeviceByID(ctx, toID)
	if errors.Is(err, db.ErrNotFound) || (err == nil && (to.RevokedAt != 0 || (to.ExpiresAt != 0 && to.ExpiresAt < s.Now().UnixMilli()))) {
		return nil, errNoTarget
	}
	// A guest sees, and can send to, only the owner's own devices.
	if err == nil && from.Role == "guest" && to.Role != "owner" {
		return nil, errNoTarget
	}
	return to, err
}

func (s *Service) nameOf(ctx context.Context, id string) string {
	if d, err := s.DB.Read().DeviceByID(ctx, id); err == nil {
		return d.Name
	}
	return "A device"
}

// describe names a drop in a notification: "sunset.png", "3 photos", "2 files".
func describe(t *db.Transfer) string {
	if t.Kind == "text" {
		return "some text"
	}
	if len(t.Items) == 1 {
		return t.Items[0].Filename
	}
	photos := true
	for _, it := range t.Items {
		photos = photos && strings.HasPrefix(it.Mime, "image/")
	}
	if photos {
		return fmt.Sprintf("%d photos", len(t.Items))
	}
	return fmt.Sprintf("%d files", len(t.Items))
}

// notifyReady pushes a drop that has fully arrived to a receiver whose app is closed.
func (s *Service) notifyReady(ctx context.Context, t *db.Transfer) {
	if !s.Push.Enabled() {
		return
	}
	from := s.nameOf(ctx, t.From)
	m := push.Message{TransferID: t.ID, Tag: t.ID}
	switch {
	case t.NeedsAccept:
		m.Title = fmt.Sprintf("%s (guest) wants to send you %s", from, describe(t))
		m.Body = "Open PiDrop to accept or decline."
	case t.Kind == "text":
		m.Title = "Text from " + from
		m.Body = t.Text
		if r := []rune(m.Body); len(r) > 120 {
			m.Body = string(r[:120]) + "…"
		}
	default:
		m.Title = describe(t)
		m.Body = "From " + from + " · " + FormatBytes(t.TotalBytes)
	}
	s.Push.NotifyOffline([]string{t.To}, m)
}

func (s *Service) tooLarge(name string) error {
	return apperr.New(http.StatusRequestEntityTooLarge, "file_too_large",
		fmt.Sprintf("%q is bigger than the %s limit.", name, FormatBytes(s.Cfg.MaxFile)))
}

// Create starts a drop and offers it to the receiver at once.
func (s *Service) Create(ctx context.Context, from *db.Device, req CreateRequest) (*View, error) {
	to, err := s.target(ctx, from, req.To)
	if err != nil {
		return nil, err
	}
	now := s.Now()

	t := &db.Transfer{
		ID: ulid.Make().String(), From: from.ID, To: to.ID, Kind: req.Kind,
		CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli(),
		// Your own devices trust each other; a guest's drop waits for Accept.
		NeedsAccept: from.Role == "guest",
	}
	switch req.Kind {
	case "text":
		if strings.TrimSpace(req.Text) == "" {
			return nil, apperr.BadRequest("Type or paste something to send.")
		}
		if len(req.Text) > maxTextBytes {
			return nil, errTooLong
		}
		t.Text, t.Status = req.Text, "ready"
		if t.NeedsAccept {
			t.Status = "awaiting_accept"
		}
		t.ReadyAt, t.ExpiresAt = now.UnixMilli(), now.Add(s.Cfg.Retention).UnixMilli()
	case "files":
		if len(req.Items) == 0 {
			return nil, errNoItems
		}
		if len(req.Items) > maxItems {
			return nil, errTooMany
		}
		for _, ni := range req.Items {
			name := CleanFilename(ni.Name)
			if ni.Size < 0 {
				return nil, apperr.BadRequest("A file size is missing.")
			}
			if ni.Size > s.Cfg.MaxFile {
				return nil, s.tooLarge(name)
			}
			t.TotalBytes += ni.Size
			t.Items = append(t.Items, db.Item{
				ID: ulid.Make().String(), TransferID: t.ID, Filename: name, Mime: cleanMime(ni.Mime, name), Size: ni.Size,
			})
		}
		if err := s.checkSpace(t.TotalBytes); err != nil {
			return nil, err
		}
		t.Status = "created"
		// Provisional: replaced with Ready + retention once all bytes are in.
		t.ExpiresAt = now.Add(s.Cfg.UploadIdle + s.Cfg.Retention).UnixMilli()
	default:
		return nil, apperr.BadRequest(`kind must be "files" or "text".`)
	}

	if err := s.DB.Tx(ctx, func(q db.Q) error { return q.InsertTransfer(ctx, t) }); err != nil {
		return nil, err
	}
	v := NewView(t)
	s.Hub.Send([]string{t.To}, "transfer.offer", map[string]any{"transfer": v})
	if t.Status == "ready" || t.Status == "awaiting_accept" {
		s.Hub.Send([]string{t.To, t.From}, "transfer.ready", map[string]any{"transfer": v})
		s.notifyReady(ctx, t)
	}
	return &v, nil
}

// checkSpace refuses an upload that would leave less than the configured
// share of the disk free.
func (s *Service) checkSpace(need int64) error {
	room, ok := s.room()
	if ok && (need < 0 || need > room) {
		return errDiskFull
	}
	return nil
}

// room is how many bytes can still be stored before the disk reaches the
// free-space reserve. ok is false when free space cannot be measured.
func (s *Service) room() (int64, bool) {
	if s.DiskUsage == nil {
		return 0, false
	}
	free, total, err := s.DiskUsage(s.Cfg.FilesDir)
	if err != nil {
		s.Log.Warn("check free space", "err", err)
		return 0, false
	}
	reserve := uint64(float64(total) * s.Cfg.MinFreePercent / 100)
	if free <= reserve {
		return 0, true
	}
	return int64(min(free-reserve, 1<<62)), true //nolint:gosec // capped below MaxInt64
}

// StoredFile is a file written to disk in one piece, before its drop exists.
type StoredFile struct {
	ItemID string
	Name   string
	Mime   string
	Size   int64
}

// StoreFile streams r into a new file for a one-shot upload (the Shortcut's
// /api/quick/send), enforcing the size limit and the free-space reserve
// while it writes. The caller must pass the result to CreateReady, or to
// DiscardFiles if the request fails.
func (s *Service) StoreFile(r io.Reader, name, mimeType string) (*StoredFile, error) {
	name = CleanFilename(name)
	limit := s.Cfg.MaxFile
	room, ok := s.room()
	if ok && room < limit {
		limit = room
	}
	if limit <= 0 {
		return nil, errDiskFull
	}
	if err := os.MkdirAll(s.Cfg.FilesDir, 0o750); err != nil {
		return nil, err
	}
	sf := &StoredFile{ItemID: ulid.Make().String(), Name: name, Mime: cleanMime(mimeType, name)}
	f, err := os.OpenFile(s.path(sf.ItemID), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	n, err := io.Copy(f, io.LimitReader(r, limit+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	sf.Size = n
	switch {
	case err != nil:
		s.removeFiles(sf.ItemID)
		return nil, apperr.BadRequest("The upload stopped before the whole file arrived. Send it again.")
	case n > limit && limit == s.Cfg.MaxFile:
		s.removeFiles(sf.ItemID)
		return nil, s.tooLarge(name)
	case n > limit:
		s.removeFiles(sf.ItemID)
		return nil, errDiskFull
	}
	return sf, nil
}

// DiscardFiles deletes files stored for a one-shot upload that failed.
func (s *Service) DiscardFiles(files []*StoredFile) {
	for _, f := range files {
		s.removeFiles(f.ItemID)
	}
}

// CreateReady records a drop whose bytes are already on the server (files
// from StoreFile, or text), and offers it to the receiver as ready.
func (s *Service) CreateReady(ctx context.Context, from *db.Device, toID string, files []*StoredFile, text string) (*View, error) {
	to, err := s.target(ctx, from, toID)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return s.Create(ctx, from, CreateRequest{To: to.ID, Kind: "text", Text: text})
	}
	if len(files) > maxItems {
		return nil, errTooMany
	}
	now := s.Now()
	t := &db.Transfer{
		ID: ulid.Make().String(), From: from.ID, To: to.ID, Kind: "files", Status: "ready",
		CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli(),
		ReadyAt: now.UnixMilli(), ExpiresAt: now.Add(s.Cfg.Retention).UnixMilli(),
	}
	for _, f := range files {
		t.TotalBytes += f.Size
		t.Items = append(t.Items, db.Item{
			ID: f.ItemID, TransferID: t.ID, Filename: f.Name, Mime: f.Mime, Size: f.Size,
			Received: f.Size, CompletedAt: now.UnixMilli(),
		})
	}
	err = s.DB.Tx(ctx, func(q db.Q) error {
		if err := q.InsertTransfer(ctx, t); err != nil {
			return err
		}
		for _, it := range t.Items {
			if err := q.CompleteItem(ctx, it.ID, now.UnixMilli()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	v := NewView(t)
	s.Hub.Send([]string{t.To}, "transfer.offer", map[string]any{"transfer": v})
	s.Hub.Send([]string{t.To, t.From}, "transfer.ready", map[string]any{"transfer": v})
	s.notifyReady(ctx, t)
	return &v, nil
}

func (s *Service) load(ctx context.Context, itemID string) (*db.Item, *db.Transfer, error) {
	it, err := s.DB.Read().ItemByID(ctx, itemID)
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil, apperr.NotFound
	}
	if err != nil {
		return nil, nil, err
	}
	t, err := s.DB.Read().TransferByID(ctx, it.TransferID)
	if err != nil {
		return nil, nil, err
	}
	return it, t, nil
}

func (s *Service) remember(itemID string, t *db.Transfer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs == nil {
		s.refs, s.saved = map[string]uploadRef{}, map[string]time.Time{}
	}
	s.refs[itemID] = uploadRef{transferID: t.ID, from: t.From, to: t.To}
}

func (s *Service) forget(itemID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.refs, itemID)
	delete(s.saved, itemID)
}

func uploading(status string) bool { return status == "created" || status == "uploading" }

// BeginUpload authorizes creating the upload for an item. The upload id
// is the item id, so the client can resume at /api/uploads/<item id>.
func (s *Service) BeginUpload(ctx context.Context, dev *db.Device, itemID string, size int64) error {
	it, t, err := s.load(ctx, itemID)
	if err != nil {
		return err
	}
	if t.From != dev.ID {
		return apperr.NotFound
	}
	if !uploading(t.Status) {
		return errGone
	}
	if it.CompletedAt != 0 {
		return apperr.New(http.StatusConflict, "already_uploaded", "This file has already arrived.")
	}
	if size != it.Size {
		return apperr.BadRequest("The file changed size since it was picked. Pick it again.")
	}
	if err := s.checkSpace(size); err != nil {
		return err
	}
	started, err := s.DB.Write().StartItemUpload(ctx, it.ID, t.ID, it.ID, s.Now().UnixMilli())
	if err != nil {
		return err
	}
	if !started {
		// The upload was created before. Allow creating it again only if its
		// files are gone (an earlier creation failed half-way); otherwise the
		// client must resume the existing upload instead.
		if _, err := os.Stat(s.path(it.ID) + ".info"); err == nil {
			return apperr.New(http.StatusConflict, "upload_exists", "This file is already uploading.")
		}
	}
	s.remember(it.ID, t)
	return nil
}

// CheckUpload authorizes reading (HEAD) or writing (PATCH) an upload.
func (s *Service) CheckUpload(ctx context.Context, dev *db.Device, itemID string, write bool) error {
	_, t, err := s.load(ctx, itemID)
	if err != nil {
		return err
	}
	if t.From != dev.ID {
		return apperr.NotFound
	}
	if (write && !uploading(t.Status)) || t.Status == "cancelled" || t.Status == "expired" {
		return errGone
	}
	s.remember(itemID, t)
	return nil
}

// Progress relays upload progress to both sides and saves it now and then,
// so an idle upload can be told apart from a slow one.
func (s *Service) Progress(itemID string, offset, size int64) {
	s.mu.Lock()
	ref, ok := s.refs[itemID]
	save := ok && s.Now().Sub(s.saved[itemID]) >= progressSaveGap
	if save {
		s.saved[itemID] = s.Now()
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	s.Hub.Send([]string{ref.from, ref.to}, "transfer.progress", map[string]any{
		"transferId": ref.transferID, "itemId": itemID, "bytes": offset, "total": size,
	})
	if save {
		if err := s.DB.Write().SetItemReceived(context.Background(), itemID, ref.transferID, offset, s.Now().UnixMilli()); err != nil {
			s.Log.Warn("save upload progress", "item", itemID, "err", err)
		}
	}
}

// CompleteItem is called once every byte of an item is on disk. When it is
// the last item, the transfer becomes ready and the receiver is told.
func (s *Service) CompleteItem(ctx context.Context, itemID string, size int64) error {
	defer s.forget(itemID)
	it, t, err := s.load(ctx, itemID)
	if err != nil {
		return err
	}
	if !uploading(t.Status) {
		s.removeFiles(it.ID)
		return errGone
	}
	if size != it.Size {
		return apperr.BadRequest("The file arrived with the wrong size. Send it again.")
	}
	now := s.Now()
	var ready bool
	err = s.DB.Tx(ctx, func(q db.Q) error {
		if err := q.CompleteItem(ctx, it.ID, now.UnixMilli()); err != nil {
			return err
		}
		n, err := q.CountIncompleteItems(ctx, t.ID)
		if err != nil || n > 0 {
			return err
		}
		ready, err = q.MarkReady(ctx, t.ID, now.UnixMilli(), now.Add(s.Cfg.Retention).UnixMilli())
		return err
	})
	if err != nil {
		return err
	}
	s.Hub.Send([]string{t.From, t.To}, "transfer.progress", map[string]any{
		"transferId": t.ID, "itemId": it.ID, "bytes": size, "total": size,
	})
	if ready {
		if t, err = s.DB.Read().TransferByID(ctx, t.ID); err == nil {
			s.Hub.Send([]string{t.To, t.From}, "transfer.ready", map[string]any{"transfer": NewView(t)})
			s.notifyReady(ctx, t)
		}
	}
	return nil
}

func (s *Service) visible(ctx context.Context, dev *db.Device, id string) (*db.Transfer, error) {
	t, err := s.DB.Read().TransferByID(ctx, id)
	if errors.Is(err, db.ErrNotFound) {
		return nil, apperr.NotFound
	}
	if err != nil {
		return nil, err
	}
	if t.From != dev.ID && t.To != dev.ID {
		return nil, apperr.NotFound
	}
	return t, nil
}

// Get returns one transfer that the device sent or received.
func (s *Service) Get(ctx context.Context, dev *db.Device, id string) (*View, error) {
	t, err := s.visible(ctx, dev, id)
	if err != nil {
		return nil, err
	}
	v := NewView(t)
	return &v, nil
}

// List returns the device's inbox ("inbox") or sent items ("sent") from the last week.
func (s *Service) List(ctx context.Context, dev *db.Device, box string) ([]View, error) {
	if box != "sent" {
		box = "inbox"
	}
	since := s.Now().Add(-historyWindow).UnixMilli()
	ts, err := s.DB.Read().ListTransfers(ctx, dev.ID, box, since, listLimit)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(ts))
	for _, t := range ts {
		out = append(out, NewView(t))
	}
	return out, nil
}

// MarkDelivered records that the receiver saved the drop, and tells the sender.
func (s *Service) MarkDelivered(ctx context.Context, dev *db.Device, id string) error {
	t, err := s.visible(ctx, dev, id)
	if err != nil {
		return err
	}
	if t.To != dev.ID {
		return apperr.Forbidden
	}
	ok, err := s.DB.Write().MarkDelivered(ctx, id, s.Now().UnixMilli())
	if err != nil {
		return err
	}
	if !ok {
		if t.Status == "delivered" {
			return nil
		}
		return errGone
	}
	s.Hub.Send([]string{t.From, t.To}, "transfer.delivered", map[string]any{"transferId": id})
	s.Push.NotifyOffline([]string{t.From}, push.Message{
		Title: "Delivered to " + dev.Name, Body: describe(t), TransferID: id, Tag: id,
	})
	return nil
}

// Accept lets the receiver take a guest's drop. It then behaves like any
// other ready drop, with a fresh retention period from now.
func (s *Service) Accept(ctx context.Context, dev *db.Device, id string) error {
	t, err := s.visible(ctx, dev, id)
	if err != nil {
		return err
	}
	if t.To != dev.ID {
		return apperr.Forbidden
	}
	now := s.Now()
	ok, err := s.DB.Write().AcceptTransfer(ctx, id, now.UnixMilli(), now.Add(s.Cfg.Retention).UnixMilli())
	if err != nil {
		return err
	}
	if !ok {
		if t.Status == "ready" || t.Status == "delivered" {
			return nil
		}
		return errGone
	}
	s.Hub.Send([]string{t.From, t.To}, "transfer.accepted", map[string]any{"transferId": id})
	return nil
}

// Decline refuses a guest's drop and deletes its files at once.
func (s *Service) Decline(ctx context.Context, dev *db.Device, id string) error {
	t, err := s.visible(ctx, dev, id)
	if err != nil {
		return err
	}
	if t.To != dev.ID {
		return apperr.Forbidden
	}
	ok, err := s.DB.Write().DeclineTransfer(ctx, id, s.Now().UnixMilli())
	if err != nil {
		return err
	}
	if !ok {
		if t.Status == "declined" {
			return nil
		}
		return errGone
	}
	s.deleteFiles(ctx, t)
	s.Hub.Send([]string{t.From, t.To}, "transfer.declined", map[string]any{"transferId": id})
	return nil
}

// CancelOrHide cancels a drop that is not delivered yet, deleting its bytes
// at once. A finished drop is instead removed from this device's history.
func (s *Service) CancelOrHide(ctx context.Context, dev *db.Device, id string) error {
	t, err := s.visible(ctx, dev, id)
	if err != nil {
		return err
	}
	now := s.Now().UnixMilli()
	cancelled, err := s.DB.Write().MarkCancelled(ctx, id, dev.ID, now)
	if err != nil {
		return err
	}
	if !cancelled {
		return s.DB.Write().HideTransfer(ctx, id, t.From == dev.ID)
	}
	s.deleteFiles(ctx, t)
	s.Hub.Send([]string{t.From, t.To}, "transfer.cancelled", map[string]any{"transferId": id, "by": dev.ID})
	return nil
}

// OpenItem opens a finished file for the sender or the receiver.
func (s *Service) OpenItem(ctx context.Context, dev *db.Device, itemID string) (*db.Item, *os.File, error) {
	it, t, err := s.load(ctx, itemID)
	if err != nil {
		return nil, nil, err
	}
	if t.From != dev.ID && t.To != dev.ID {
		return nil, nil, apperr.NotFound
	}
	if t.FilesDeletedAt != 0 || t.Status == "cancelled" || t.Status == "expired" || t.Status == "declined" {
		return nil, nil, errFilesDeleted
	}
	if t.To == dev.ID && t.Status == "awaiting_accept" {
		return nil, nil, errAwaiting
	}
	if it.CompletedAt == 0 {
		return nil, nil, errStillSending
	}
	f, err := os.Open(s.path(it.ID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, errFilesDeleted
	}
	return it, f, err
}

func (s *Service) removeFiles(itemID string) {
	for _, p := range []string{s.path(itemID), s.path(itemID) + ".info"} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.Log.Warn("delete file", "path", p, "err", err)
		}
	}
}

func (s *Service) deleteFiles(ctx context.Context, t *db.Transfer) {
	for _, it := range t.Items {
		s.removeFiles(it.ID)
		s.forget(it.ID)
	}
	if err := s.DB.Write().MarkFilesDeleted(ctx, t.ID, s.Now().UnixMilli()); err != nil {
		s.Log.Error("mark files deleted", "transfer", t.ID, "err", err)
	}
}

// Cleanup cancels idle uploads, deletes files past their retention, and
// prunes old history rows and stray files.
func (s *Service) Cleanup(ctx context.Context) error {
	now := s.Now()
	w := s.DB.Write()

	idle, err := w.IdleUploads(ctx, now.Add(-s.Cfg.UploadIdle).UnixMilli())
	if err != nil {
		return err
	}
	for _, id := range idle {
		if ok, err := w.MarkCancelled(ctx, id, "system", now.UnixMilli()); err == nil && ok {
			if t, err := s.DB.Read().TransferByID(ctx, id); err == nil {
				s.Hub.Send([]string{t.From, t.To}, "transfer.cancelled", map[string]any{"transferId": id, "by": "system"})
			}
		}
	}

	due, err := w.TransfersWithFilesToDelete(ctx, now.UnixMilli())
	if err != nil {
		return err
	}
	for _, id := range due {
		t, err := s.DB.Read().TransferByID(ctx, id)
		if err != nil {
			continue
		}
		s.deleteFiles(ctx, t)
		if t.Status == "ready" {
			s.Hub.Send([]string{t.From, t.To}, "transfer.expired", map[string]any{"transferId": id})
		}
	}

	if _, err := w.ExpireTextTransfers(ctx, now.UnixMilli()); err != nil {
		return err
	}
	removed, err := w.DeleteOldTransfers(ctx, now.Add(-s.Cfg.HistoryRetention).UnixMilli())
	if err != nil {
		return err
	}
	if len(idle)+len(due) > 0 || removed > 0 {
		s.Log.Info("cleanup", "idle_cancelled", len(idle), "files_deleted", len(due), "history_removed", removed)
	}
	return s.removeStrays(ctx, now)
}

// removeStrays deletes files on disk that no current item owns, such as
// uploads left behind by a crash. Recent files are left alone, since their
// transfer may have been created a moment ago.
func (s *Service) removeStrays(ctx context.Context, now time.Time) error {
	entries, err := os.ReadDir(s.Cfg.FilesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	owned, err := s.DB.Read().ItemIDsWithFiles(ctx)
	if err != nil {
		return err
	}
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".info")
		if owned[id] || e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > time.Hour {
			s.removeFiles(id)
		}
	}
	return nil
}

// Run calls Cleanup now and then every interval until ctx ends.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := s.Cleanup(ctx); err != nil && ctx.Err() == nil {
			s.Log.Error("cleanup", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// CleanFilename keeps only the last path segment of a client's file name,
// strips control characters, and caps its length. The result is for
// display only; files on disk are named by item id.
func CleanFilename(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, name))
	if name == "" || name == "." || name == ".." {
		return "file"
	}
	if utf8.RuneCountInString(name) > maxNameRunes {
		ext := filepath.Ext(name)
		if utf8.RuneCountInString(ext) > 20 {
			ext = ""
		}
		base := []rune(strings.TrimSuffix(name, ext))
		name = string(base[:maxNameRunes-utf8.RuneCountInString(ext)]) + ext
	}
	return name
}

func cleanMime(m, name string) string {
	if mt, _, err := mime.ParseMediaType(m); err == nil && strings.Count(mt, "/") == 1 && len(mt) <= 127 {
		return mt
	}
	if t := mime.TypeByExtension(strings.ToLower(filepath.Ext(name))); t != "" {
		if mt, _, err := mime.ParseMediaType(t); err == nil {
			return mt
		}
	}
	return "application/octet-stream"
}

// FormatBytes renders a size for people: 10 GB, 512 MB, 3.4 kB.
func FormatBytes(n int64) string {
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d bytes", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	v := float64(n) / float64(div)
	suffix := []string{"kB", "MB", "GB", "TB", "PB"}[exp]
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d %s", int64(v), suffix)
	}
	return fmt.Sprintf("%.1f %s", v, suffix)
}
