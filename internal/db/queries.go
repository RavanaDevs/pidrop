package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Times are Unix milliseconds; zero means "not set" (NULL in the database).

// Device is a paired device or a guest.
type Device struct {
	ID         string
	Name       string
	Platform   string
	Role       string // owner | guest
	CreatedAt  int64
	LastSeenAt int64
	ExpiresAt  int64
	RevokedAt  int64
	// HasShortcut is true once a Shortcut token has been issued for this device.
	HasShortcut bool
	// HasPush is true while the device has a Web Push subscription.
	HasPush bool
}

const deviceCols = "id, name, platform, role, created_at, last_seen_at, expires_at, revoked_at, " +
	"shortcut_hash IS NOT NULL, push_sub IS NOT NULL"

func scanDevice(s interface{ Scan(...any) error }) (*Device, error) {
	var d Device
	var lastSeen, expires, revoked sql.NullInt64
	if err := s.Scan(&d.ID, &d.Name, &d.Platform, &d.Role, &d.CreatedAt, &lastSeen, &expires, &revoked, &d.HasShortcut, &d.HasPush); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	d.LastSeenAt, d.ExpiresAt, d.RevokedAt = lastSeen.Int64, expires.Int64, revoked.Int64
	return &d, nil
}

// InsertDevice stores a new device with the hash of its cookie token.
func (q Q) InsertDevice(ctx context.Context, d *Device, tokenHash []byte) error {
	_, err := q.q.ExecContext(ctx,
		`INSERT INTO devices (id, name, platform, role, token_hash, created_at, last_seen_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ID, d.Name, d.Platform, d.Role, tokenHash, d.CreatedAt, nullable(d.LastSeenAt), nullable(d.ExpiresAt))
	return err
}

// ActiveDeviceByToken finds the unrevoked, unexpired device holding a token.
func (q Q) ActiveDeviceByToken(ctx context.Context, tokenHash []byte, now int64) (*Device, error) {
	return scanDevice(q.q.QueryRowContext(ctx,
		`SELECT `+deviceCols+` FROM devices
		 WHERE token_hash = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`,
		tokenHash, now))
}

// ActiveDeviceByShortcut finds the unrevoked, unexpired device holding a Shortcut token.
func (q Q) ActiveDeviceByShortcut(ctx context.Context, tokenHash []byte, now int64) (*Device, error) {
	return scanDevice(q.q.QueryRowContext(ctx,
		`SELECT `+deviceCols+` FROM devices
		 WHERE shortcut_hash = ? AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`,
		tokenHash, now))
}

// SetShortcutHash stores a device's Shortcut token hash, or clears it when hash is nil.
func (q Q) SetShortcutHash(ctx context.Context, id string, hash []byte) error {
	_, err := q.q.ExecContext(ctx, `UPDATE devices SET shortcut_hash = ? WHERE id = ?`, hash, id)
	return err
}

// SetPushSub stores a device's Web Push subscription (JSON), or clears it when sub is empty.
func (q Q) SetPushSub(ctx context.Context, id, sub string) error {
	_, err := q.q.ExecContext(ctx, `UPDATE devices SET push_sub = ? WHERE id = ?`, nullable(sub), id)
	return err
}

// PushSub returns a device's Web Push subscription, or "" if it has none.
func (q Q) PushSub(ctx context.Context, id string) (string, error) {
	var sub sql.NullString
	err := q.q.QueryRowContext(ctx,
		`SELECT push_sub FROM devices WHERE id = ? AND revoked_at IS NULL`, id).Scan(&sub)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return sub.String, err
}

// DeviceByID finds a device, revoked or not.
func (q Q) DeviceByID(ctx context.Context, id string) (*Device, error) {
	return scanDevice(q.q.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id))
}

// ActiveDevices lists every unrevoked, unexpired device, oldest first.
func (q Q) ActiveDevices(ctx context.Context, now int64) ([]Device, error) {
	rows, err := q.q.QueryContext(ctx,
		`SELECT `+deviceCols+` FROM devices
		 WHERE revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)
		 ORDER BY created_at`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// CountActiveOwners counts owner devices that are not revoked.
func (q Q) CountActiveOwners(ctx context.Context) (int, error) {
	var n int
	err := q.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM devices WHERE role = 'owner' AND revoked_at IS NULL`).Scan(&n)
	return n, err
}

// TouchDevice records that a device was just seen.
func (q Q) TouchDevice(ctx context.Context, id string, now int64) error {
	_, err := q.q.ExecContext(ctx, `UPDATE devices SET last_seen_at = ? WHERE id = ?`, now, id)
	return err
}

// UpdateDevice renames a device and sets its platform.
func (q Q) UpdateDevice(ctx context.Context, id, name, platform string) error {
	_, err := q.q.ExecContext(ctx, `UPDATE devices SET name = ?, platform = ? WHERE id = ?`, name, platform, id)
	return err
}

// RevokeDevice revokes a device; it reports false if it was already revoked.
func (q Q) RevokeDevice(ctx context.Context, id string, now int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE devices SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`, now, id))
}

// Setting reads a key; the second result is false if it is not set.
func (q Q) Setting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := q.q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

// SetSetting writes a key.
func (q Q) SetSetting(ctx context.Context, key, value string) error {
	_, err := q.q.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// DeleteSettings removes keys.
func (q Q) DeleteSettings(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if _, err := q.q.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, k); err != nil {
			return err
		}
	}
	return nil
}

// PairRequest is a device asking to join.
type PairRequest struct {
	ID         string
	Code       string
	Name       string
	Platform   string
	SecretHash []byte
	Status     string // pending | approved | denied | claimed
	DeviceID   string
	CreatedAt  int64
	ExpiresAt  int64
}

const pairCols = "id, code, name, platform, secret_hash, status, device_id, created_at, expires_at"

func scanPair(s interface{ Scan(...any) error }) (*PairRequest, error) {
	var p PairRequest
	var dev sql.NullString
	if err := s.Scan(&p.ID, &p.Code, &p.Name, &p.Platform, &p.SecretHash, &p.Status, &dev, &p.CreatedAt, &p.ExpiresAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	p.DeviceID = dev.String
	return &p, nil
}

// InsertPairRequest stores a new request.
func (q Q) InsertPairRequest(ctx context.Context, p *PairRequest) error {
	_, err := q.q.ExecContext(ctx,
		`INSERT INTO pair_requests (id, code, name, platform, secret_hash, status, created_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Code, p.Name, p.Platform, p.SecretHash, p.Status, p.CreatedAt, p.ExpiresAt)
	return err
}

// PairRequestByID finds a request.
func (q Q) PairRequestByID(ctx context.Context, id string) (*PairRequest, error) {
	return scanPair(q.q.QueryRowContext(ctx, `SELECT `+pairCols+` FROM pair_requests WHERE id = ?`, id))
}

// PendingPairRequests lists requests still waiting for an owner.
func (q Q) PendingPairRequests(ctx context.Context, now int64) ([]PairRequest, error) {
	rows, err := q.q.QueryContext(ctx,
		`SELECT `+pairCols+` FROM pair_requests WHERE status = 'pending' AND expires_at > ? ORDER BY created_at`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PairRequest
	for rows.Next() {
		p, err := scanPair(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// DecidePairRequest moves a pending, unexpired request to approved or denied.
// expiresAt becomes the deadline for the requester to collect its cookie.
func (q Q) DecidePairRequest(ctx context.Context, id, status string, now, expiresAt int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE pair_requests SET status = ?, expires_at = ?
		 WHERE id = ? AND status = 'pending' AND expires_at > ?`, status, expiresAt, id, now))
}

// ClaimPairRequest marks an approved request as used by a new device.
func (q Q) ClaimPairRequest(ctx context.Context, id, deviceID string, now int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE pair_requests SET status = 'claimed', device_id = ?
		 WHERE id = ? AND status = 'approved' AND expires_at > ?`, deviceID, id, now))
}

// DeleteOldPairRequests removes requests created before cutoff.
func (q Q) DeleteOldPairRequests(ctx context.Context, cutoff int64) error {
	_, err := q.q.ExecContext(ctx, `DELETE FROM pair_requests WHERE created_at < ?`, cutoff)
	return err
}

// InsertInvite stores a QR invite.
func (q Q) InsertInvite(ctx context.Context, tokenHash []byte, createdBy string, expiresAt int64) error {
	_, err := q.q.ExecContext(ctx,
		`INSERT INTO pair_invites (token_hash, created_by, expires_at) VALUES (?, ?, ?)`,
		tokenHash, createdBy, expiresAt)
	return err
}

// UseInvite marks an unused, unexpired invite as used. It reports false otherwise.
func (q Q) UseInvite(ctx context.Context, tokenHash []byte, now int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE pair_invites SET used_at = ? WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		now, tokenHash, now))
}

// DeleteOldInvites removes invites that expired before cutoff.
func (q Q) DeleteOldInvites(ctx context.Context, cutoff int64) error {
	_, err := q.q.ExecContext(ctx, `DELETE FROM pair_invites WHERE expires_at < ?`, cutoff)
	return err
}

// Transfer is one drop: one or more files, or a piece of text.
type Transfer struct {
	ID             string
	From           string
	To             string
	Kind           string // files | text
	Text           string
	Status         string
	NeedsAccept    bool
	TotalBytes     int64
	CreatedAt      int64
	UpdatedAt      int64
	ReadyAt        int64
	DeliveredAt    int64
	ExpiresAt      int64
	FilesDeletedAt int64
	CancelledBy    string
	SenderHidden   bool
	ReceiverHidden bool
	Items          []Item
}

// Item is one file in a transfer.
type Item struct {
	ID          string
	TransferID  string
	Filename    string
	Mime        string
	Size        int64
	UploadID    string
	Received    int64
	CompletedAt int64
}

const transferCols = `id, from_device, to_device, kind, text, status, needs_accept, total_bytes,
	created_at, updated_at, ready_at, delivered_at, expires_at, files_deleted_at, cancelled_by,
	sender_hidden, receiver_hidden`

func scanTransfer(s interface{ Scan(...any) error }) (*Transfer, error) {
	var t Transfer
	var text, cancelledBy sql.NullString
	var ready, delivered, filesDeleted sql.NullInt64
	err := s.Scan(&t.ID, &t.From, &t.To, &t.Kind, &text, &t.Status, &t.NeedsAccept, &t.TotalBytes,
		&t.CreatedAt, &t.UpdatedAt, &ready, &delivered, &t.ExpiresAt, &filesDeleted, &cancelledBy,
		&t.SenderHidden, &t.ReceiverHidden)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	t.Text, t.CancelledBy = text.String, cancelledBy.String
	t.ReadyAt, t.DeliveredAt, t.FilesDeletedAt = ready.Int64, delivered.Int64, filesDeleted.Int64
	return &t, nil
}

const itemCols = "id, transfer_id, filename, mime, size_bytes, upload_id, received, completed_at"

func scanItem(s interface{ Scan(...any) error }) (*Item, error) {
	var it Item
	var upload sql.NullString
	var completed sql.NullInt64
	err := s.Scan(&it.ID, &it.TransferID, &it.Filename, &it.Mime, &it.Size, &upload, &it.Received, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	it.UploadID, it.CompletedAt = upload.String, completed.Int64
	return &it, nil
}

// InsertTransfer stores a transfer and its items.
func (q Q) InsertTransfer(ctx context.Context, t *Transfer) error {
	_, err := q.q.ExecContext(ctx,
		`INSERT INTO transfers (id, from_device, to_device, kind, text, status, needs_accept, total_bytes,
		   created_at, updated_at, ready_at, expires_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.From, t.To, t.Kind, nullable(t.Text), t.Status, t.NeedsAccept, t.TotalBytes,
		t.CreatedAt, t.UpdatedAt, nullable(t.ReadyAt), t.ExpiresAt)
	if err != nil {
		return err
	}
	for _, it := range t.Items {
		if _, err := q.q.ExecContext(ctx,
			`INSERT INTO items (id, transfer_id, filename, mime, size_bytes) VALUES (?, ?, ?, ?, ?)`,
			it.ID, t.ID, it.Filename, it.Mime, it.Size); err != nil {
			return err
		}
	}
	return nil
}

// TransferByID finds a transfer with its items.
func (q Q) TransferByID(ctx context.Context, id string) (*Transfer, error) {
	t, err := scanTransfer(q.q.QueryRowContext(ctx, `SELECT `+transferCols+` FROM transfers WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	if err := q.attachItems(ctx, []*Transfer{t}); err != nil {
		return nil, err
	}
	return t, nil
}

// ListTransfers lists a device's inbox (box "inbox") or sent items (box "sent")
// created after since, newest first.
func (q Q) ListTransfers(ctx context.Context, deviceID, box string, since int64, limit int) ([]*Transfer, error) {
	where := "to_device = ? AND receiver_hidden = 0"
	if box == "sent" {
		where = "from_device = ? AND sender_hidden = 0"
	}
	rows, err := q.q.QueryContext(ctx,
		`SELECT `+transferCols+` FROM transfers WHERE `+where+` AND created_at > ?
		 ORDER BY created_at DESC LIMIT ?`, deviceID, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Transfer
	for rows.Next() {
		t, err := scanTransfer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, q.attachItems(ctx, out)
}

func (q Q) attachItems(ctx context.Context, ts []*Transfer) error {
	if len(ts) == 0 {
		return nil
	}
	byID := make(map[string]*Transfer, len(ts))
	args := make([]any, len(ts))
	for i, t := range ts {
		byID[t.ID] = t
		args[i] = t.ID
	}
	rows, err := q.q.QueryContext(ctx,
		`SELECT `+itemCols+` FROM items WHERE transfer_id IN (?`+strings.Repeat(",?", len(ts)-1)+`)
		 ORDER BY rowid`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return err
		}
		t := byID[it.TransferID]
		t.Items = append(t.Items, *it)
	}
	return rows.Err()
}

// ItemByID finds an item.
func (q Q) ItemByID(ctx context.Context, id string) (*Item, error) {
	return scanItem(q.q.QueryRowContext(ctx, `SELECT `+itemCols+` FROM items WHERE id = ?`, id))
}

// StartItemUpload records the tus upload id for an item that has none yet,
// and moves its transfer from created to uploading.
func (q Q) StartItemUpload(ctx context.Context, itemID, transferID, uploadID string, now int64) (bool, error) {
	ok, err := affected(q.q.ExecContext(ctx,
		`UPDATE items SET upload_id = ? WHERE id = ? AND upload_id IS NULL`, uploadID, itemID))
	if err != nil || !ok {
		return ok, err
	}
	_, err = q.q.ExecContext(ctx,
		`UPDATE transfers SET status = CASE status WHEN 'created' THEN 'uploading' ELSE status END, updated_at = ?
		 WHERE id = ?`, now, transferID)
	return true, err
}

// SetItemReceived records upload progress and bumps the transfer's activity time.
func (q Q) SetItemReceived(ctx context.Context, itemID, transferID string, received, now int64) error {
	if _, err := q.q.ExecContext(ctx,
		`UPDATE items SET received = ? WHERE id = ? AND completed_at IS NULL`, received, itemID); err != nil {
		return err
	}
	_, err := q.q.ExecContext(ctx, `UPDATE transfers SET updated_at = ? WHERE id = ?`, now, transferID)
	return err
}

// CompleteItem marks an item's bytes as all received.
// It is also used for files that arrive in one piece through /api/quick/send.
func (q Q) CompleteItem(ctx context.Context, itemID string, now int64) error {
	_, err := q.q.ExecContext(ctx,
		`UPDATE items SET received = size_bytes, completed_at = ? WHERE id = ? AND completed_at IS NULL`, now, itemID)
	return err
}

// CountIncompleteItems counts a transfer's items still uploading.
func (q Q) CountIncompleteItems(ctx context.Context, transferID string) (int, error) {
	var n int
	err := q.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM items WHERE transfer_id = ? AND completed_at IS NULL`, transferID).Scan(&n)
	return n, err
}

// MarkReady moves a transfer from created or uploading to ready, or to
// awaiting_accept when it comes from a guest.
func (q Q) MarkReady(ctx context.Context, id string, now, expiresAt int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE transfers SET status = CASE WHEN needs_accept = 1 THEN 'awaiting_accept' ELSE 'ready' END,
		   ready_at = ?, updated_at = ?, expires_at = ?
		 WHERE id = ? AND status IN ('created', 'uploading')`, now, now, expiresAt, id))
}

// AcceptTransfer moves a guest's drop from awaiting_accept to ready.
func (q Q) AcceptTransfer(ctx context.Context, id string, now, expiresAt int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE transfers SET status = 'ready', updated_at = ?, expires_at = ?
		 WHERE id = ? AND status = 'awaiting_accept'`, now, expiresAt, id))
}

// DeclineTransfer moves a guest's drop from awaiting_accept to declined.
func (q Q) DeclineTransfer(ctx context.Context, id string, now int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE transfers SET status = 'declined', updated_at = ?
		 WHERE id = ? AND status = 'awaiting_accept'`, now, id))
}

// MarkDelivered moves a ready transfer to delivered.
func (q Q) MarkDelivered(ctx context.Context, id string, now int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE transfers SET status = 'delivered', delivered_at = ?, updated_at = ?
		 WHERE id = ? AND status = 'ready'`, now, now, id))
}

// MarkCancelled cancels a transfer that is not yet delivered.
func (q Q) MarkCancelled(ctx context.Context, id, by string, now int64) (bool, error) {
	return affected(q.q.ExecContext(ctx,
		`UPDATE transfers SET status = 'cancelled', cancelled_by = ?, updated_at = ?
		 WHERE id = ? AND status IN ('created', 'uploading', 'ready', 'awaiting_accept')`, by, now, id))
}

// HideTransfer removes a finished transfer from one side's history.
func (q Q) HideTransfer(ctx context.Context, id string, sender bool) error {
	col := "receiver_hidden"
	if sender {
		col = "sender_hidden"
	}
	_, err := q.q.ExecContext(ctx, `UPDATE transfers SET `+col+` = 1 WHERE id = ?`, id)
	return err
}

// IdleUploads lists unfinished uploads with no activity since cutoff.
func (q Q) IdleUploads(ctx context.Context, cutoff int64) ([]string, error) {
	return q.ids(ctx, `SELECT id FROM transfers WHERE status IN ('created', 'uploading') AND updated_at < ?`, cutoff)
}

// TransfersWithFilesToDelete lists transfers whose files are still on disk but
// should not be: past their expiry, cancelled, or declined.
func (q Q) TransfersWithFilesToDelete(ctx context.Context, now int64) ([]string, error) {
	return q.ids(ctx,
		`SELECT id FROM transfers WHERE kind = 'files' AND files_deleted_at IS NULL
		 AND (expires_at < ? OR status IN ('cancelled', 'declined'))`, now)
}

// MarkFilesDeleted records that a transfer's files are gone. Transfers that
// were waiting to be collected become expired.
func (q Q) MarkFilesDeleted(ctx context.Context, id string, now int64) error {
	_, err := q.q.ExecContext(ctx,
		`UPDATE transfers SET files_deleted_at = ?,
		   status = CASE WHEN status IN ('ready', 'awaiting_accept') THEN 'expired' ELSE status END
		 WHERE id = ?`, now, id)
	return err
}

// ExpireTextTransfers marks uncollected text transfers past their expiry as expired.
func (q Q) ExpireTextTransfers(ctx context.Context, now int64) ([]string, error) {
	ids, err := q.ids(ctx,
		`SELECT id FROM transfers WHERE kind = 'text' AND status IN ('ready', 'awaiting_accept') AND expires_at < ?`, now)
	if err != nil || len(ids) == 0 {
		return ids, err
	}
	_, err = q.q.ExecContext(ctx,
		`UPDATE transfers SET status = 'expired', text = NULL
		 WHERE kind = 'text' AND status IN ('ready', 'awaiting_accept') AND expires_at < ?`, now)
	return ids, err
}

// DeleteOldTransfers removes history rows created before cutoff whose files
// are already gone. Their items go with them.
func (q Q) DeleteOldTransfers(ctx context.Context, cutoff int64) (int64, error) {
	res, err := q.q.ExecContext(ctx,
		`DELETE FROM transfers WHERE created_at < ? AND (kind = 'text' OR files_deleted_at IS NOT NULL)`, cutoff)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ItemIDsWithFiles lists items whose files may still be on disk.
func (q Q) ItemIDsWithFiles(ctx context.Context) (map[string]bool, error) {
	ids, err := q.ids(ctx,
		`SELECT i.id FROM items i JOIN transfers t ON t.id = i.transfer_id WHERE t.files_deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m, nil
}

func (q Q) ids(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := q.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
