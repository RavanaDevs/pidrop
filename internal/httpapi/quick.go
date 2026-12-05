package httpapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/RavanaDevs/pidrop/internal/apperr"
	"github.com/RavanaDevs/pidrop/internal/auth"
	"github.com/RavanaDevs/pidrop/internal/db"
	"github.com/RavanaDevs/pidrop/internal/devices"
	"github.com/RavanaDevs/pidrop/internal/transfers"
)

// The /api/quick endpoints serve the "Send to PiDrop" Shortcut on iPhone
// and Mac. They authenticate with the device's Shortcut token as a Bearer
// token, never with cookies, so the app-header check does not apply, and
// they answer in plain text, which Shortcuts can show as-is.

// POST /api/devices/me/shortcut: issue a token, shown once.
func (s *Server) shortcutIssue(w http.ResponseWriter, r *http.Request, d *db.Device) {
	token, err := s.Devices.IssueShortcut(r.Context(), d)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("shortcut token issued", "device", d.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"token": token})
}

// DELETE /api/devices/me/shortcut
func (s *Server) shortcutRevoke(w http.ResponseWriter, r *http.Request, d *db.Device) {
	if err := s.Devices.RevokeShortcut(r.Context(), d); err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("shortcut token revoked", "device", d.ID)
	w.WriteHeader(http.StatusNoContent)
}

func quickFail(w http.ResponseWriter, s *Server, err error) {
	e, ok := apperr.As(err)
	if !ok {
		s.Log.Error("quick request failed", "err", err)
		e = apperr.Internal
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(e.Status)
	_, _ = io.WriteString(w, e.Message+"\n") //nolint:gosec // text/plain with nosniff: never rendered as HTML
}

var errBadShortcut = apperr.New(http.StatusUnauthorized, "bad_shortcut_token",
	"This Shortcut's token isn't valid. Create a new one in PiDrop's Settings and paste it into the Shortcut.")

// shortcutDevice finds the device whose Shortcut token is in the request.
func (s *Server) shortcutDevice(r *http.Request) (*db.Device, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(token) == "" {
		return nil, errBadShortcut
	}
	d, err := s.DB.Read().ActiveDeviceByShortcut(r.Context(), auth.Hash(strings.TrimSpace(token)), time.Now().UnixMilli())
	if errors.Is(err, db.ErrNotFound) {
		return nil, errBadShortcut
	}
	if err != nil {
		return nil, err
	}
	if d.Role != "owner" {
		return nil, apperr.Forbidden
	}
	return d, nil
}

type quickTarget struct{ label, id string }

// quickTargets lists the devices a Shortcut can send to, oldest first.
// Devices that share a name get " (2)", " (3)" so every label is unique.
func (s *Server) quickTargets(r *http.Request, self *db.Device) ([]quickTarget, error) {
	list, err := s.Devices.List(r.Context())
	if err != nil {
		return nil, err
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].CreatedAt < list[j].CreatedAt })
	seen := map[string]int{}
	var out []quickTarget
	for _, d := range list {
		label := d.Name
		seen[strings.ToLower(d.Name)]++
		if n := seen[strings.ToLower(d.Name)]; n > 1 {
			label = fmt.Sprintf("%s (%d)", d.Name, n)
		}
		if d.ID != self.ID {
			out = append(out, quickTarget{label: label, id: d.ID})
		}
	}
	return out, nil
}

// GET /api/quick/targets: device names, one per line, for "Choose from List".
func (s *Server) quickTargetsList(w http.ResponseWriter, r *http.Request) {
	d, err := s.shortcutDevice(r)
	if err != nil {
		quickFail(w, s, err)
		return
	}
	targets, err := s.quickTargets(r, d)
	if err != nil {
		quickFail(w, s, err)
		return
	}
	labels := make([]string, len(targets))
	for i, t := range targets {
		labels[i] = t.label
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, strings.Join(labels, "\n"))
}

func readField(p io.Reader, limit int64) (string, bool) {
	b, err := io.ReadAll(io.LimitReader(p, limit+1))
	if err != nil || int64(len(b)) > limit {
		return "", false
	}
	return string(b), true
}

// POST /api/quick/send: a multipart form with "to" (a name from
// /api/quick/targets) and one or more "file" fields, or a "text" field.
// Files stream straight to disk; nothing is buffered in memory or in /tmp.
func (s *Server) quickSend(w http.ResponseWriter, r *http.Request) {
	d, err := s.shortcutDevice(r)
	if err != nil {
		quickFail(w, s, err)
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		quickFail(w, s, apperr.BadRequest("Send a form with a \"to\" field and a \"file\" or \"text\" field."))
		return
	}

	var to, text string
	var files []*transfers.StoredFile
	done := false
	defer func() {
		if !done {
			s.Transfers.DiscardFiles(files)
		}
	}()
	for {
		p, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			quickFail(w, s, apperr.BadRequest("The upload stopped before it finished. Send it again."))
			return
		}
		switch p.FormName() {
		case "to":
			v, ok := readField(p, 200)
			if !ok {
				quickFail(w, s, apperr.BadRequest("The device name is too long."))
				return
			}
			to = strings.TrimSpace(v)
		case "text":
			v, ok := readField(p, 64<<10)
			if !ok {
				quickFail(w, s, apperr.BadRequest("That text is too long. Send it as a file instead."))
				return
			}
			text = v
		case "file", "files":
			sf, err := s.Transfers.StoreFile(p, p.FileName(), p.Header.Get("Content-Type"))
			if err != nil {
				quickFail(w, s, err)
				return
			}
			files = append(files, sf)
		}
		_ = p.Close()
	}

	if to == "" {
		quickFail(w, s, apperr.BadRequest("Choose a device to send to (the \"to\" field)."))
		return
	}
	if len(files) == 0 && strings.TrimSpace(text) == "" {
		quickFail(w, s, apperr.BadRequest("There's nothing to send. Share a file, photo, link or some text."))
		return
	}
	targets, err := s.quickTargets(r, d)
	if err != nil {
		quickFail(w, s, err)
		return
	}
	var target *quickTarget
	for i, t := range targets {
		if t.label == to || t.id == to || (target == nil && strings.EqualFold(t.label, to)) {
			target = &targets[i]
			if t.label == to || t.id == to {
				break
			}
		}
	}
	if target == nil {
		quickFail(w, s, apperr.New(http.StatusNotFound, "device_not_found",
			fmt.Sprintf("There's no device called %q. Run the Shortcut again to pick from the list.", to)))
		return
	}
	if _, err := s.Transfers.CreateReady(r.Context(), d, target.id, files, text); err != nil {
		quickFail(w, s, err)
		return
	}
	done = true
	what := "the text"
	if len(files) == 1 {
		what = files[0].Name
	} else if len(files) > 1 {
		what = fmt.Sprintf("%d files", len(files))
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintf(w, "Sent %s to %s.\n", what, target.label) //nolint:gosec // text/plain with nosniff
}

// deviceMeView is the device's own view, including its Shortcut state.
func (s *Server) deviceMeView(d *db.Device) devices.View {
	v := devices.NewView(d, s.Hub.IsOnline(d.ID))
	v.HasShortcut = d.HasShortcut
	return v
}
