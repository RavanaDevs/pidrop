// Package uploads receives file bytes over tus, so a multi-GB upload
// resumes from the last saved byte after a dropped connection.
package uploads

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tus/tusd/v2/pkg/filestore"
	tus "github.com/tus/tusd/v2/pkg/handler"
	"github.com/tus/tusd/v2/pkg/memorylocker"
	expslog "golang.org/x/exp/slog"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/auth"
	"github.com/RavanaDevs/pidrop/internal/db"
)

// BasePath is where the tus endpoints live.
const BasePath = "/api/uploads/"

// Transfers is the part of the transfers service that uploads report to.
type Transfers interface {
	BeginUpload(ctx context.Context, dev *db.Device, itemID string, size int64) error
	CheckUpload(ctx context.Context, dev *db.Device, itemID string, write bool) error
	Progress(itemID string, offset, size int64)
	CompleteItem(ctx context.Context, itemID string, size int64) error
}

// Handler serves the tus protocol under BasePath.
type Handler struct {
	tus       *tus.Handler
	transfers Transfers
	log       *slog.Logger
}

// New stores uploads in dir, one file per item named by the item id.
func New(dir string, maxSize int64, transfers Transfers, log *slog.Logger) (*Handler, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	composer := tus.NewStoreComposer()
	filestore.New(dir).UseIn(composer)
	// The memory locker lets a resuming client take over an upload whose
	// old connection is still hanging after a Wi-Fi drop.
	memorylocker.New().UseIn(composer)

	h := &Handler{transfers: transfers, log: log}
	t, err := tus.NewHandler(tus.Config{
		StoreComposer:           composer,
		BasePath:                BasePath,
		MaxSize:                 maxSize,
		DisableDownload:         true, // downloads go through /api/items/{id}/content
		DisableTermination:      true, // cancelling goes through DELETE /api/transfers/{id}
		DisableConcatenation:    true,
		NotifyUploadProgress:    true,
		UploadProgressInterval:  250 * time.Millisecond,
		RespectForwardedHeaders: true, // behind Caddy, so Location uses https and the public host
		// tusd logs through golang.org/x/exp/slog; keep only its warnings.
		Logger:                  expslog.New(expslog.NewJSONHandler(os.Stdout, &expslog.HandlerOptions{Level: expslog.LevelWarn})),
		PreUploadCreateCallback: h.beforeCreate,
		PreFinishResponseCallback: func(ev tus.HookEvent) (tus.HTTPResponse, error) {
			return tus.HTTPResponse{}, tusError(transfers.CompleteItem(ev.Context, ev.Upload.ID, ev.Upload.Size))
		},
	})
	if err != nil {
		return nil, err
	}
	h.tus = t
	go func() {
		for ev := range t.UploadProgress {
			transfers.Progress(ev.Upload.ID, ev.Upload.Offset, ev.Upload.Size)
		}
	}()
	return h, nil
}

// beforeCreate checks that the upload belongs to an item of a drop this
// device is sending, and makes the item id the upload id. Client metadata
// (including the file name) is dropped, so nothing from the client is
// used to build a path on disk.
func (h *Handler) beforeCreate(ev tus.HookEvent) (tus.HTTPResponse, tus.FileInfoChanges, error) {
	dev := auth.DeviceFrom(ev.Context)
	if dev == nil {
		return tus.HTTPResponse{}, tus.FileInfoChanges{}, tusError(apperr.Unauthorized)
	}
	if ev.Upload.SizeIsDeferred {
		return tus.HTTPResponse{}, tus.FileInfoChanges{}, tusError(apperr.BadRequest("Upload-Length is required."))
	}
	itemID := ev.Upload.MetaData["item_id"]
	if err := h.transfers.BeginUpload(ev.Context, dev, itemID, ev.Upload.Size); err != nil {
		return tus.HTTPResponse{}, tus.FileInfoChanges{}, tusError(err)
	}
	return tus.HTTPResponse{}, tus.FileInfoChanges{ID: itemID, MetaData: tus.MetaData{}}, nil
}

// ServeHTTP checks the device before handing the request to tus: creation
// is checked in beforeCreate, and resuming (HEAD) or writing (PATCH) needs
// an upload that this device is sending.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	dev := auth.DeviceFrom(r.Context())
	if dev == nil {
		apperr.Write(w, h.log, apperr.Unauthorized)
		return
	}
	switch r.Method {
	case http.MethodPost, http.MethodOptions:
	case http.MethodHead, http.MethodPatch:
		id := strings.TrimPrefix(r.URL.Path, BasePath)
		if err := h.transfers.CheckUpload(r.Context(), dev, id, r.Method == http.MethodPatch); err != nil {
			apperr.Write(w, h.log, err)
			return
		}
	default:
		w.Header().Set("Allow", "POST, HEAD, PATCH, OPTIONS")
		apperr.Write(w, h.log, apperr.New(http.StatusMethodNotAllowed, "method_not_allowed", "That isn't supported."))
		return
	}
	http.StripPrefix(BasePath, h.tus).ServeHTTP(w, r)
}

// tusError turns an error into a tus error with PiDrop's JSON error body.
func tusError(err error) error {
	if err == nil {
		return nil
	}
	e, ok := apperr.As(err)
	if !ok {
		e = apperr.Internal
	}
	var b apperr.Body
	b.Error.Code, b.Error.Message = e.Code, e.Message
	body, _ := json.Marshal(b)
	return tus.Error{
		ErrorCode: e.Code,
		Message:   e.Message,
		HTTPResponse: tus.HTTPResponse{
			StatusCode: e.Status,
			Body:       string(body),
			Header:     tus.HTTPHeader{"Content-Type": "application/json; charset=utf-8"},
		},
	}
}
