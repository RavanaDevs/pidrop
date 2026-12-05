package app_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/coder/websocket"

	"github.com/RavanaDevs/pidrop/internal/app"
	"github.com/RavanaDevs/pidrop/internal/config"
	"github.com/RavanaDevs/pidrop/internal/db"
)

// clock is a fake time source the tests move forward.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type env struct {
	t     *testing.T
	srv   *httptest.Server
	app   *app.App
	clock *clock
	cfg   config.Config
}

func newEnv(t *testing.T) *env {
	t.Helper()
	return newEnvWith(t, nil, app.Options{})
}

// newEnvWith adds environment settings and app options, such as VAPID keys
// and a fake push sender.
func newEnvWith(t *testing.T, extra map[string]string, opts app.Options) *env {
	t.Helper()
	dir := t.TempDir()
	vars := map[string]string{
		"PIDROP_DATA_DIR":   dir,
		"PIDROP_PUBLIC_URL": "http://drop.example.test",
	}
	for k, v := range extra {
		vars[k] = v
	}
	cfg, err := config.Load(func(k string) string { return vars[k] })
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	database, err := db.Open(ctx, cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	clk := &clock{t: time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if testing.Verbose() {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>PiDrop</title>")}}
	opts.Now = clk.Now
	opts.DiskUsage = func(string) (uint64, uint64, error) { return 900 << 30, 1000 << 30, nil }
	a, err := app.New(cfg, database, log, "test", web, opts)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler)
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, app: a, clock: clk, cfg: cfg}
}

// device is one browser: its own cookie jar.
type device struct {
	e    *env
	name string
	c    *http.Client
	id   string
}

func (e *env) newDevice(name string) *device {
	jar, _ := cookiejar.New(nil)
	return &device{e: e, name: name, c: &http.Client{Jar: jar}}
}

func (d *device) request(method, path string, body io.Reader, header http.Header) *http.Response {
	d.e.t.Helper()
	req, err := http.NewRequest(method, d.e.srv.URL+path, body)
	if err != nil {
		d.e.t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	if method != http.MethodGet && method != http.MethodHead && req.Header.Get("X-PiDrop") == "" {
		req.Header.Set("X-PiDrop", "1")
	}
	resp, err := d.c.Do(req)
	if err != nil {
		d.e.t.Fatal(err)
	}
	return resp
}

// call sends JSON, checks the status, and decodes the reply into out.
func (d *device) call(method, path string, in any, wantStatus int, out any) {
	d.e.t.Helper()
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	resp := d.request(method, path, body, http.Header{"Content-Type": {"application/json"}})
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		d.e.t.Fatalf("%s %s %s: status %d, want %d: %s", d.name, method, path, resp.StatusCode, wantStatus, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			d.e.t.Fatalf("%s %s: decode %s: %v", method, path, raw, err)
		}
	}
}

type deviceResp struct {
	Device struct {
		ID   string `json:"id"`
		Role string `json:"role"`
	} `json:"device"`
}

// setupOwner makes a device the first owner through the setup link.
func (e *env) setupOwner(name string) *device {
	e.t.Helper()
	link, err := e.app.Pairing.IssueSetupLink(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	d := e.newDevice(name)
	var r deviceResp
	d.call("POST", "/api/setup/claim", map[string]string{"token": fragment(e.t, link, "token"), "name": name, "platform": "macos"}, 201, &r)
	d.id = r.Device.ID
	return d
}

// invite pairs a new device through a QR invite created by owner.
func (e *env) invite(owner *device, name string) *device {
	e.t.Helper()
	var inv struct{ URL string }
	owner.call("POST", "/api/pair/invites", nil, 201, &inv)
	d := e.newDevice(name)
	var r deviceResp
	d.call("POST", "/api/pair/invites/claim", map[string]string{"token": fragment(e.t, inv.URL, "invite"), "name": name, "platform": "ios"}, 201, &r)
	d.id = r.Device.ID
	return d
}

func fragment(t *testing.T, link, key string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	v, err := url.ParseQuery(u.Fragment)
	if err != nil || v.Get(key) == "" {
		t.Fatalf("link %q has no %s", link, key)
	}
	return v.Get(key)
}

type wsMsg struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type ws struct {
	t    *testing.T
	conn *websocket.Conn
	msgs chan wsMsg
}

func (d *device) connect() *ws {
	d.e.t.Helper()
	u := "ws" + strings.TrimPrefix(d.e.srv.URL, "http") + "/ws"
	conn, _, err := websocket.Dial(context.Background(), u, &websocket.DialOptions{HTTPClient: d.c})
	if err != nil {
		d.e.t.Fatalf("%s: dial ws: %v", d.name, err)
	}
	w := &ws{t: d.e.t, conn: conn, msgs: make(chan wsMsg, 256)}
	go func() {
		defer close(w.msgs)
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			var m wsMsg
			_ = json.Unmarshal(data, &m)
			w.msgs <- m
		}
	}()
	d.e.t.Cleanup(func() { _ = conn.CloseNow() })
	return w
}

// expect waits for the next message of type typ, skipping others.
func (w *ws) expect(typ string) json.RawMessage {
	w.t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case m, ok := <-w.msgs:
			if !ok {
				w.t.Fatalf("websocket closed while waiting for %s", typ)
			}
			if m.Type == typ {
				return m.Data
			}
		case <-timeout:
			w.t.Fatalf("timed out waiting for %s", typ)
		}
	}
}

func TestSetupLinkWorksOnce(t *testing.T) {
	e := newEnv(t)
	link, err := e.app.Pairing.IssueSetupLink(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	token := fragment(t, link, "token")
	a := e.newDevice("MacBook")
	var r deviceResp
	a.call("POST", "/api/setup/claim", map[string]string{"token": token, "name": "MacBook", "platform": "macos"}, 201, &r)
	if r.Device.Role != "owner" {
		t.Fatalf("role = %q, want owner", r.Device.Role)
	}
	a.call("GET", "/api/devices/me", nil, 200, nil)

	b := e.newDevice("Intruder")
	b.call("POST", "/api/setup/claim", map[string]string{"token": token, "name": "Intruder"}, 410, nil)

	if _, issued, err := e.app.Pairing.SetupLinkIfUnclaimed(context.Background()); err != nil || issued {
		t.Fatalf("setup link issued again after an owner exists (issued=%v, err=%v)", issued, err)
	}
}

func TestPairByRequestAndApprove(t *testing.T) {
	e := newEnv(t)
	owner := e.setupOwner("MacBook")
	ownerWS := owner.connect()
	ownerWS.expect("presence")

	laptop := e.newDevice("Windows Laptop")
	var req struct {
		ID   string `json:"id"`
		Code string `json:"code"`
	}
	laptop.call("POST", "/api/pair/requests", map[string]string{"name": "Windows Laptop", "platform": "windows"}, 201, &req)
	if len(req.Code) != 4 {
		t.Fatalf("code = %q, want 4 digits", req.Code)
	}

	var shown struct{ ID, Name, Code string }
	_ = json.Unmarshal(ownerWS.expect("pair.request"), &shown)
	if shown.ID != req.ID || shown.Code != req.Code || shown.Name != "Windows Laptop" {
		t.Fatalf("owner saw %+v, want request %s with code %s", shown, req.ID, req.Code)
	}

	var poll struct{ Status string }
	laptop.call("GET", "/api/pair/requests/"+req.ID, nil, 200, &poll)
	if poll.Status != "pending" {
		t.Fatalf("status = %q, want pending", poll.Status)
	}
	// Someone else polling the same id learns nothing: it lacks the cookie.
	e.newDevice("Snooper").call("GET", "/api/pair/requests/"+req.ID, nil, 404, nil)

	owner.call("POST", "/api/pair/requests/"+req.ID+"/approve", nil, 204, nil)
	ownerWS.expect("pair.resolved")

	laptop.call("GET", "/api/pair/requests/"+req.ID, nil, 200, &poll)
	if poll.Status != "approved" {
		t.Fatalf("status = %q, want approved", poll.Status)
	}
	var list struct {
		Devices []struct{ ID, Name string }
		Me      string
	}
	laptop.call("GET", "/api/devices", nil, 200, &list)
	if len(list.Devices) != 2 || list.Me == "" {
		t.Fatalf("laptop sees %+v, want 2 devices and its own id", list)
	}
	ownerWS.expect("presence")

	// A decided request cannot be approved again.
	owner.call("POST", "/api/pair/requests/"+req.ID+"/approve", nil, 410, nil)
}

func TestPairRequestDeniedAndExpired(t *testing.T) {
	e := newEnv(t)
	owner := e.setupOwner("MacBook")

	denied := e.newDevice("Stranger")
	var req struct{ ID string }
	denied.call("POST", "/api/pair/requests", map[string]string{"name": "Stranger"}, 201, &req)
	owner.call("POST", "/api/pair/requests/"+req.ID+"/deny", nil, 204, nil)
	var poll struct{ Status string }
	denied.call("GET", "/api/pair/requests/"+req.ID, nil, 200, &poll)
	if poll.Status != "denied" {
		t.Fatalf("status = %q, want denied", poll.Status)
	}
	denied.call("GET", "/api/devices", nil, 401, nil)

	late := e.newDevice("Late")
	late.call("POST", "/api/pair/requests", map[string]string{"name": "Late"}, 201, &req)
	e.clock.Advance(3 * time.Minute)
	owner.call("POST", "/api/pair/requests/"+req.ID+"/approve", nil, 410, nil)
	late.call("GET", "/api/pair/requests/"+req.ID, nil, 200, &poll)
	if poll.Status != "expired" {
		t.Fatalf("status = %q, want expired", poll.Status)
	}
}

func TestPairRequestsAreRateLimited(t *testing.T) {
	e := newEnv(t)
	e.setupOwner("MacBook")
	d := e.newDevice("Spammer")
	for i := range 5 {
		d.call("POST", "/api/pair/requests", map[string]string{"name": fmt.Sprintf("Spam %d", i)}, 201, nil)
	}
	d.call("POST", "/api/pair/requests", map[string]string{"name": "Spam 6"}, 429, nil)
}

func TestInviteWorksOnce(t *testing.T) {
	e := newEnv(t)
	owner := e.setupOwner("MacBook")
	var inv struct{ URL string }
	owner.call("POST", "/api/pair/invites", nil, 201, &inv)
	token := fragment(t, inv.URL, "invite")
	e.newDevice("Phone").call("POST", "/api/pair/invites/claim", map[string]string{"token": token, "name": "Phone"}, 201, nil)
	e.newDevice("Copycat").call("POST", "/api/pair/invites/claim", map[string]string{"token": token, "name": "Copycat"}, 410, nil)

	owner.call("POST", "/api/pair/invites", nil, 201, &inv)
	e.clock.Advance(11 * time.Minute)
	e.newDevice("Slow").call("POST", "/api/pair/invites/claim", map[string]string{"token": fragment(t, inv.URL, "invite"), "name": "Slow"}, 410, nil)
}

type transferResp struct {
	Transfer struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Text   string `json:"text"`
		Items  []struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Size     int64  `json:"size"`
			Complete bool   `json:"complete"`
		} `json:"items"`
	} `json:"transfer"`
}

func randomBytes(t *testing.T, n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// tusCreate creates the upload for an item and returns its URL path.
func (d *device) tusCreate(itemID string, size int) string {
	d.e.t.Helper()
	resp := d.request("POST", "/api/uploads/", nil, http.Header{
		"Tus-Resumable":   {"1.0.0"},
		"Upload-Length":   {strconv.Itoa(size)},
		"Upload-Metadata": {"item_id " + base64.StdEncoding.EncodeToString([]byte(itemID)) + ",filename " + base64.StdEncoding.EncodeToString([]byte("../../etc/passwd"))},
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		d.e.t.Fatalf("tus create: %d %s", resp.StatusCode, b)
	}
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		d.e.t.Fatal(err)
	}
	if !strings.HasSuffix(loc.Path, "/"+itemID) {
		d.e.t.Fatalf("upload URL %q does not end in the item id", loc.Path)
	}
	return loc.Path
}

func (d *device) tusOffset(path string) int64 {
	d.e.t.Helper()
	resp := d.request("HEAD", path, nil, http.Header{"Tus-Resumable": {"1.0.0"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		d.e.t.Fatalf("tus HEAD: status %d", resp.StatusCode)
	}
	n, _ := strconv.ParseInt(resp.Header.Get("Upload-Offset"), 10, 64)
	return n
}

func (d *device) tusPatch(path string, offset int64, body io.Reader) (*http.Response, error) {
	req, _ := http.NewRequest("PATCH", d.e.srv.URL+path, body)
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Offset", strconv.FormatInt(offset, 10))
	req.Header.Set("Content-Type", "application/offset+octet-stream")
	req.Header.Set("X-PiDrop", "1")
	return d.c.Do(req)
}

// dropAfter is a request body that fails after n bytes, like Wi-Fi turning off.
type dropAfter struct {
	r io.Reader
	n int
}

func (d *dropAfter) Read(p []byte) (int, error) {
	if d.n <= 0 {
		return 0, errors.New("wi-fi dropped")
	}
	if len(p) > d.n {
		p = p[:d.n]
	}
	n, err := d.r.Read(p)
	d.n -= n
	return n, err
}

func TestSendResumeDownloadDeliver(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")
	phoneWS := phone.connect()
	macWS := mac.connect()

	data := randomBytes(t, 3<<20)
	var tr transferResp
	mac.call("POST", "/api/transfers", map[string]any{
		"to": phone.id, "kind": "files",
		"items": []map[string]any{
			{"name": "holiday/../vidéo 1.mp4", "size": len(data), "mime": "video/mp4"},
			{"name": "empty.txt", "size": 0, "mime": "text/plain"},
		},
	}, 201, &tr)
	if tr.Transfer.Status != "created" || len(tr.Transfer.Items) != 2 {
		t.Fatalf("created %+v", tr.Transfer)
	}
	if got := tr.Transfer.Items[0].Name; got != "vidéo 1.mp4" {
		t.Fatalf("file name = %q, want the last path segment only", got)
	}
	phoneWS.expect("transfer.offer")
	video, empty := tr.Transfer.Items[0], tr.Transfer.Items[1]

	// The empty file completes on creation.
	mac.tusCreate(empty.ID, 0)

	// Upload the video, but drop the connection after 1 MB.
	up := mac.tusCreate(video.ID, len(data))
	if resp, err := mac.tusPatch(up, 0, &dropAfter{r: bytes.NewReader(data), n: 1 << 20}); err == nil {
		resp.Body.Close()
		t.Fatalf("PATCH succeeded with a dropped body: %d", resp.StatusCode)
	}
	var offset int64
	deadline := time.Now().Add(5 * time.Second)
	for offset == 0 && time.Now().Before(deadline) {
		offset = mac.tusOffset(up)
		time.Sleep(20 * time.Millisecond)
	}
	if offset <= 0 || offset > 1<<20 {
		t.Fatalf("offset after drop = %d, want between 1 and 1 MiB", offset)
	}
	// Resume from the saved offset, not from zero.
	resp, err := mac.tusPatch(up, offset, bytes.NewReader(data[offset:]))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("resume PATCH: status %d", resp.StatusCode)
	}

	var ready transferResp
	_ = json.Unmarshal(phoneWS.expect("transfer.ready"), &ready)
	if ready.Transfer.Status != "ready" {
		t.Fatalf("ready event carries status %q", ready.Transfer.Status)
	}
	macWS.expect("transfer.ready")

	// The client's file name never reaches the disk: only item ids do.
	entries, _ := os.ReadDir(e.cfg.FilesDir())
	for _, en := range entries {
		if n := strings.TrimSuffix(en.Name(), ".info"); n != video.ID && n != empty.ID {
			t.Errorf("unexpected file on disk: %s", en.Name())
		}
	}

	// Ranged download, as a resuming browser would ask.
	resp = phone.request("GET", "/api/items/"+video.ID+"/content", nil, http.Header{"Range": {"bytes=100-199"}})
	part, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(part, data[100:200]) {
		t.Fatalf("range download: status %d, %d bytes", resp.StatusCode, len(part))
	}

	resp = phone.request("GET", "/api/items/"+video.ID+"/content", nil, nil)
	full, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(full, data) {
		t.Fatalf("download differs from upload (%d vs %d bytes)", len(full), len(data))
	}
	cd := resp.Header.Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, "filename*=UTF-8''vid%C3%A9o%201.mp4") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("download lacks X-Content-Type-Options: nosniff")
	}
	resp = phone.request("GET", "/api/items/"+video.ID+"/content?inline=1", nil, nil)
	resp.Body.Close()
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
		t.Errorf("video preview Content-Disposition = %q, want inline", cd)
	}
	resp = phone.request("GET", "/api/items/"+empty.ID+"/content?inline=1", nil, nil)
	resp.Body.Close()
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Errorf("text file Content-Disposition = %q, want attachment", cd)
	}

	// Only the receiver can mark it delivered; the sender hears about it.
	mac.call("POST", "/api/transfers/"+tr.Transfer.ID+"/delivered", nil, 403, nil)
	phone.call("POST", "/api/transfers/"+tr.Transfer.ID+"/delivered", nil, 204, nil)
	macWS.expect("transfer.delivered")

	var inbox struct {
		Transfers []struct{ ID, Status string }
	}
	phone.call("GET", "/api/transfers?box=inbox", nil, 200, &inbox)
	if len(inbox.Transfers) != 1 || inbox.Transfers[0].Status != "delivered" {
		t.Fatalf("inbox = %+v", inbox.Transfers)
	}

	// Removing a delivered drop hides it for that side only.
	phone.call("DELETE", "/api/transfers/"+tr.Transfer.ID, nil, 204, nil)
	phone.call("GET", "/api/transfers?box=inbox", nil, 200, &inbox)
	var sent struct{ Transfers []struct{ ID string } }
	mac.call("GET", "/api/transfers?box=sent", nil, 200, &sent)
	if len(inbox.Transfers) != 0 || len(sent.Transfers) != 1 {
		t.Fatalf("after hide: inbox %d, sent %d; want 0 and 1", len(inbox.Transfers), len(sent.Transfers))
	}
}

func TestTextTransfer(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")
	phoneWS := phone.connect()

	var tr transferResp
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "text", "text": "https://example.com/recipe"}, 201, &tr)
	if tr.Transfer.Status != "ready" {
		t.Fatalf("text status = %q, want ready", tr.Transfer.Status)
	}
	var ready transferResp
	_ = json.Unmarshal(phoneWS.expect("transfer.ready"), &ready)
	if ready.Transfer.Text != "https://example.com/recipe" {
		t.Fatalf("text = %q", ready.Transfer.Text)
	}
	phone.call("POST", "/api/transfers/"+tr.Transfer.ID+"/delivered", nil, 204, nil)

	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "text", "text": strings.Repeat("x", 65<<10)}, 400, nil)
	mac.call("POST", "/api/transfers", map[string]any{"to": mac.id, "kind": "text", "text": "hi"}, 400, nil)
}

func TestCancelStopsUploadAndDeletesBytes(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")
	macWS := mac.connect()

	data := randomBytes(t, 1<<20)
	var tr transferResp
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "files",
		"items": []map[string]any{{"name": "big.bin", "size": len(data)}}}, 201, &tr)
	item := tr.Transfer.Items[0]
	up := mac.tusCreate(item.ID, len(data))
	resp, err := mac.tusPatch(up, 0, bytes.NewReader(data[:512<<10]))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	phone.call("DELETE", "/api/transfers/"+tr.Transfer.ID, nil, 204, nil)
	macWS.expect("transfer.cancelled")

	if _, err := os.Stat(filepath.Join(e.cfg.FilesDir(), item.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("upload bytes still on disk after cancel (err=%v)", err)
	}
	resp, err = mac.tusPatch(up, 512<<10, bytes.NewReader(data[512<<10:]))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusGone {
		t.Fatalf("PATCH after cancel: status %d, want 410", resp.StatusCode)
	}
}

func TestAccessRules(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")
	laptop := e.invite(mac, "Laptop")

	var tr transferResp
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "files",
		"items": []map[string]any{{"name": "a.txt", "size": 3}}}, 201, &tr)
	item := tr.Transfer.Items[0]

	// Another paired device cannot see, download, upload to, or cancel it.
	laptop.call("GET", "/api/transfers/"+tr.Transfer.ID, nil, 404, nil)
	laptop.call("GET", "/api/items/"+item.ID+"/content", nil, 404, nil)
	laptop.call("DELETE", "/api/transfers/"+tr.Transfer.ID, nil, 404, nil)
	resp := laptop.request("HEAD", "/api/uploads/"+item.ID, nil, http.Header{"Tus-Resumable": {"1.0.0"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("laptop HEAD on mac's upload: %d, want 404", resp.StatusCode)
	}
	// The receiver cannot upload into the sender's drop either.
	resp = phone.request("POST", "/api/uploads/", nil, http.Header{
		"Tus-Resumable": {"1.0.0"}, "Upload-Length": {"3"},
		"Upload-Metadata": {"item_id " + base64.StdEncoding.EncodeToString([]byte(item.ID))},
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("receiver creating the upload: %d, want 404", resp.StatusCode)
	}
	// A file still on its way cannot be downloaded.
	phone.call("GET", "/api/items/"+item.ID+"/content", nil, 409, nil)

	// No cookie, no access; no app header, no state change.
	stranger := e.newDevice("Stranger")
	stranger.call("GET", "/api/devices", nil, 401, nil)
	resp = mac.request("POST", "/api/transfers", strings.NewReader(`{}`), http.Header{"X-Pidrop": {"0"}})
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without app header: %d, want 403", resp.StatusCode)
	}

	// A revoked device is cut off at once, WebSocket included.
	laptopWS := laptop.connect()
	laptopWS.expect("presence")
	mac.call("DELETE", "/api/devices/"+laptop.id, nil, 204, nil)
	laptop.call("GET", "/api/devices", nil, 401, nil)
	select {
	case _, ok := <-laptopWS.msgs:
		for ok {
			_, ok = <-laptopWS.msgs
		}
	case <-time.After(5 * time.Second):
		t.Fatal("revoked device's WebSocket stayed open")
	}
	// Only owner devices may revoke; the phone is an owner device, the
	// revoked laptop is nobody.
	laptop.call("DELETE", "/api/devices/"+phone.id, nil, 401, nil)
}

func TestSizeAndSpaceLimits(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "files",
		"items": []map[string]any{{"name": "huge.iso", "size": int64(11e9)}}}, 413, nil)
	// 900 GiB free of 1000 GiB; with 10% kept free, 850 GiB does not fit.
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "files",
		"items": []map[string]any{
			{"name": "a.bin", "size": int64(9e9)}, {"name": "b.bin", "size": int64(9e9)},
		}}, 201, nil)
	var r struct{ Error struct{ Code string } }
	items := make([]map[string]any, 0, 100)
	for i := range 100 {
		items = append(items, map[string]any{"name": fmt.Sprintf("%d.bin", i), "size": int64(9e9)})
	}
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "files", "items": items}, 507, &r)
	if r.Error.Code != "disk_full" {
		t.Fatalf("code = %q, want disk_full", r.Error.Code)
	}
}

func TestRetentionCleanup(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")

	// A finished drop: files go 24 hours after Ready.
	var done transferResp
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "files",
		"items": []map[string]any{{"name": "a.txt", "size": 5}}}, 201, &done)
	doneItem := done.Transfer.Items[0]
	up := mac.tusCreate(doneItem.ID, 5)
	resp, err := mac.tusPatch(up, 0, strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// An abandoned upload: cancelled after 6 idle hours.
	var idle transferResp
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "files",
		"items": []map[string]any{{"name": "b.bin", "size": 10}}}, 201, &idle)
	idleItem := idle.Transfer.Items[0]
	up = mac.tusCreate(idleItem.ID, 10)
	resp, err = mac.tusPatch(up, 0, strings.NewReader("12345"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	exists := func(id string) bool {
		_, err := os.Stat(filepath.Join(e.cfg.FilesDir(), id))
		return err == nil
	}
	status := func(id string) string {
		var tr transferResp
		mac.call("GET", "/api/transfers/"+id, nil, 200, &tr)
		return tr.Transfer.Status
	}

	e.clock.Advance(7 * time.Hour)
	if err := e.app.Transfers.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if status(idle.Transfer.ID) != "cancelled" || exists(idleItem.ID) {
		t.Fatalf("idle upload: status %q, file exists %v; want cancelled and gone", status(idle.Transfer.ID), exists(idleItem.ID))
	}
	if status(done.Transfer.ID) != "ready" || !exists(doneItem.ID) {
		t.Fatal("finished drop was cleaned up before its retention ended")
	}

	e.clock.Advance(18 * time.Hour)
	if err := e.app.Transfers.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if status(done.Transfer.ID) != "expired" || exists(doneItem.ID) {
		t.Fatalf("after 25 h: status %q, file exists %v; want expired and gone", status(done.Transfer.ID), exists(doneItem.ID))
	}
	phone.call("GET", "/api/items/"+doneItem.ID+"/content", nil, 410, nil)

	e.clock.Advance(30 * 24 * time.Hour)
	if err := e.app.Transfers.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	mac.call("GET", "/api/transfers/"+done.Transfer.ID, nil, 404, nil)
}

func TestWebAppAndHealth(t *testing.T) {
	e := newEnv(t)
	d := e.newDevice("Browser")
	for _, p := range []string{"/", "/setup", "/pair"} {
		resp := d.request("GET", p, nil, nil)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), "<title>PiDrop</title>") {
			t.Errorf("GET %s: %d %q", p, resp.StatusCode, b)
		}
	}
	d.call("GET", "/api/nope", nil, 404, nil)
	var h struct {
		Status string
		DB     string
		Disk   struct{ Low bool }
	}
	d.call("GET", "/healthz", nil, 200, &h)
	if h.Status != "ok" || h.DB != "ok" || h.Disk.Low {
		t.Fatalf("healthz = %+v", h)
	}
}

func TestShareFallbackAndManifest(t *testing.T) {
	e := newEnv(t)
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Post(e.srv.URL+"/share", "multipart/form-data; boundary=x", strings.NewReader("--x--"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/?share=unavailable" {
		t.Fatalf("POST /share without a service worker: %d to %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}
