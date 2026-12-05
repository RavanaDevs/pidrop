package app_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"testing"
)

// shortcutCall is what the iPhone Shortcut sends: a Bearer token, no
// cookies, no app header.
func (e *env) shortcutCall(method, path, token string, body io.Reader, contentType string) (int, string) {
	e.t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, body)
	if err != nil {
		e.t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

type formPart struct {
	field, filename, mime string
	data                  []byte
}

func multipartBody(t *testing.T, parts ...formPart) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.filename == "" {
			_ = w.WriteField(p.field, string(p.data))
			continue
		}
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+p.field+`"; filename="`+p.filename+`"`)
		h.Set("Content-Type", p.mime)
		fw, err := w.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(p.data)
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func TestShortcutSend(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")
	laptop := e.invite(mac, "Laptop")
	e.invite(mac, "laptop") // same name, different case: gets a suffix
	macWS := mac.connect()

	var tok struct{ Token string }
	phone.call("POST", "/api/devices/me/shortcut", nil, 201, &tok)
	if len(tok.Token) < 40 {
		t.Fatalf("token %q looks too short", tok.Token)
	}
	var me struct {
		Device struct{ HasShortcut bool } `json:"device"`
	}
	phone.call("GET", "/api/devices/me", nil, 200, &me)
	if !me.Device.HasShortcut {
		t.Fatal("hasShortcut is false after issuing a token")
	}

	status, body := e.shortcutCall("GET", "/api/quick/targets", tok.Token, nil, "")
	if status != 200 || body != "MacBook\nLaptop\nlaptop (2)" {
		t.Fatalf("targets: %d %q, want the other devices, one per line, with unique names", status, body)
	}

	photo := randomBytes(t, 200<<10)
	form, ct := multipartBody(t,
		formPart{field: "to", data: []byte("MacBook")},
		formPart{field: "file", filename: "IMG_0042.HEIC", mime: "image/heic", data: photo},
	)
	status, body = e.shortcutCall("POST", "/api/quick/send", tok.Token, form, ct)
	if status != 200 || body != "Sent IMG_0042.HEIC to MacBook." {
		t.Fatalf("send file: %d %q", status, body)
	}
	var ready transferResp
	_ = json.Unmarshal(macWS.expect("transfer.ready"), &ready)
	if ready.Transfer.Status != "ready" || len(ready.Transfer.Items) != 1 || ready.Transfer.Items[0].Name != "IMG_0042.HEIC" {
		t.Fatalf("mac got %+v", ready.Transfer)
	}
	resp := mac.request("GET", "/api/items/"+ready.Transfer.Items[0].ID+"/content", nil, nil)
	got, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(got, photo) {
		t.Fatalf("downloaded %d bytes, want the %d sent", len(got), len(photo))
	}

	// A link goes in the text field, to a name matched without case.
	form, ct = multipartBody(t,
		formPart{field: "to", data: []byte("LAPTOP")},
		formPart{field: "text", data: []byte("https://example.com/article")},
	)
	if status, body = e.shortcutCall("POST", "/api/quick/send", tok.Token, form, ct); status != 200 {
		t.Fatalf("send text: %d %q", status, body)
	}
	var inbox struct {
		Transfers []struct{ Kind, Text, From string }
	}
	laptop.call("GET", "/api/transfers?box=inbox", nil, 200, &inbox)
	if len(inbox.Transfers) != 1 || inbox.Transfers[0].Text != "https://example.com/article" || inbox.Transfers[0].From != phone.id {
		t.Fatalf("laptop inbox = %+v", inbox.Transfers)
	}

	form, ct = multipartBody(t, formPart{field: "to", data: []byte("Toaster")}, formPart{field: "text", data: []byte("hi")})
	if status, body = e.shortcutCall("POST", "/api/quick/send", tok.Token, form, ct); status != 404 || !strings.Contains(body, "Toaster") {
		t.Fatalf("unknown device: %d %q", status, body)
	}
	form, ct = multipartBody(t, formPart{field: "to", data: []byte("MacBook")})
	if status, _ = e.shortcutCall("POST", "/api/quick/send", tok.Token, form, ct); status != 400 {
		t.Fatalf("nothing to send: %d, want 400", status)
	}
}

func TestShortcutTokenRules(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")

	if status, _ := e.shortcutCall("GET", "/api/quick/targets", "", nil, ""); status != 401 {
		t.Fatalf("no token: %d, want 401", status)
	}
	if status, _ := e.shortcutCall("GET", "/api/quick/targets", "made-up-token", nil, ""); status != 401 {
		t.Fatalf("wrong token: %d, want 401", status)
	}
	// The device cookie is not a Shortcut token.
	resp := phone.request("GET", "/api/quick/targets", nil, nil)
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("cookie on /api/quick: %d, want 401", resp.StatusCode)
	}

	var first, second struct{ Token string }
	phone.call("POST", "/api/devices/me/shortcut", nil, 201, &first)
	phone.call("POST", "/api/devices/me/shortcut", nil, 201, &second)
	if status, _ := e.shortcutCall("GET", "/api/quick/targets", first.Token, nil, ""); status != 401 {
		t.Fatalf("replaced token still works: %d", status)
	}
	if status, _ := e.shortcutCall("GET", "/api/quick/targets", second.Token, nil, ""); status != 200 {
		t.Fatalf("new token: %d, want 200", status)
	}
	phone.call("DELETE", "/api/devices/me/shortcut", nil, 204, nil)
	if status, _ := e.shortcutCall("GET", "/api/quick/targets", second.Token, nil, ""); status != 401 {
		t.Fatalf("revoked token still works: %d", status)
	}

	// Revoking the device revokes its Shortcut too.
	phone.call("POST", "/api/devices/me/shortcut", nil, 201, &first)
	mac.call("DELETE", "/api/devices/"+phone.id, nil, 204, nil)
	if status, _ := e.shortcutCall("GET", "/api/quick/targets", first.Token, nil, ""); status != 401 {
		t.Fatalf("revoked device's token still works: %d", status)
	}
}
