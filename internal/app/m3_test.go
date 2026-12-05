package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/RavanaDevs/pidrop/internal/app"
	"github.com/RavanaDevs/pidrop/internal/push"
)

func TestGuestMode(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")

	// Closed by default: nobody can join as a guest.
	anna := e.newDevice("Anna")
	var errBody struct{ Error struct{ Code string } }
	anna.call("POST", "/api/guests", map[string]string{"name": "Anna"}, 403, &errBody)
	if errBody.Error.Code != "not_visible" {
		t.Fatalf("code = %q, want not_visible", errBody.Error.Code)
	}

	var vis struct{ Until int64 }
	mac.call("POST", "/api/visibility", map[string]bool{"open": true}, 200, &vis)
	if want := e.clock.Now().Add(10 * time.Minute).UnixMilli(); vis.Until != want {
		t.Fatalf("until = %d, want %d", vis.Until, want)
	}
	anna.call("GET", "/api/visibility", nil, 200, &vis) // public
	if vis.Until == 0 {
		t.Fatal("visibility looks closed to a device on the Wi-Fi")
	}

	var joined struct {
		Device struct {
			ID        string
			Role      string
			ExpiresAt int64
		}
	}
	anna.call("POST", "/api/guests", map[string]string{"name": "Anna", "platform": "android"}, 201, &joined)
	if joined.Device.Role != "guest" || joined.Device.ExpiresAt != e.clock.Now().Add(time.Hour).UnixMilli() {
		t.Fatalf("guest = %+v, want role guest expiring in an hour", joined.Device)
	}
	anna.id = joined.Device.ID
	bob := e.newDevice("Bob")
	bob.call("POST", "/api/guests", map[string]string{"name": "Bob"}, 201, &joined)
	bob.id = joined.Device.ID

	// A guest sees only the owner's devices; owners see the guests too.
	var list struct{ Devices []struct{ ID, Role string } }
	anna.call("GET", "/api/devices", nil, 200, &list)
	if len(list.Devices) != 2 || list.Devices[0].Role != "owner" || list.Devices[1].Role != "owner" {
		t.Fatalf("guest sees %+v, want only the two owner devices", list.Devices)
	}
	annaWS := anna.connect()
	var presence struct{ Devices []struct{ Role string } }
	_ = json.Unmarshal(annaWS.expect("presence"), &presence)
	for _, d := range presence.Devices {
		if d.Role != "owner" {
			t.Fatalf("guest's presence lists a %s device", d.Role)
		}
	}
	mac.call("GET", "/api/devices", nil, 200, &list)
	if len(list.Devices) != 4 {
		t.Fatalf("owner sees %d devices, want 4", len(list.Devices))
	}

	// Guests cannot run the house.
	anna.call("POST", "/api/visibility", map[string]bool{"open": true}, 403, nil)
	anna.call("POST", "/api/pair/invites", nil, 403, nil)
	anna.call("POST", "/api/transfers", map[string]any{"to": bob.id, "kind": "text", "text": "hi"}, 404, nil)

	// Every drop from a guest waits for Accept, and can't be downloaded before.
	macWS := mac.connect()
	var text transferResp
	anna.call("POST", "/api/transfers", map[string]any{"to": mac.id, "kind": "text", "text": "hello from Anna"}, 201, &text)
	if text.Transfer.Status != "awaiting_accept" {
		t.Fatalf("guest text status = %q, want awaiting_accept", text.Transfer.Status)
	}
	var offered transferResp
	_ = json.Unmarshal(macWS.expect("transfer.ready"), &offered)
	if offered.Transfer.Status != "awaiting_accept" {
		t.Fatalf("owner was told %q, want awaiting_accept", offered.Transfer.Status)
	}

	var file transferResp
	anna.call("POST", "/api/transfers", map[string]any{"to": mac.id, "kind": "files",
		"items": []map[string]any{{"name": "photo.jpg", "size": 5, "mime": "image/jpeg"}}}, 201, &file)
	up := anna.tusCreate(file.Transfer.Items[0].ID, 5)
	resp, err := anna.tusPatch(up, 0, strings.NewReader("12345"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	var got transferResp
	mac.call("GET", "/api/transfers/"+file.Transfer.ID, nil, 200, &got)
	if got.Transfer.Status != "awaiting_accept" {
		t.Fatalf("guest file status = %q, want awaiting_accept", got.Transfer.Status)
	}
	mac.call("GET", "/api/items/"+file.Transfer.Items[0].ID+"/content", nil, 403, nil)
	phone.call("POST", "/api/transfers/"+file.Transfer.ID+"/accept", nil, 404, nil) // not the receiver

	mac.call("POST", "/api/transfers/"+file.Transfer.ID+"/accept", nil, 204, nil)
	annaWS.expect("transfer.accepted")
	resp = mac.request("GET", "/api/items/"+file.Transfer.Items[0].ID+"/content", nil, nil)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "12345" {
		t.Fatalf("download after accept: %d %q", resp.StatusCode, body)
	}

	mac.call("POST", "/api/transfers/"+text.Transfer.ID+"/decline", nil, 204, nil)
	annaWS.expect("transfer.declined")
	mac.call("GET", "/api/transfers/"+text.Transfer.ID, nil, 200, &got)
	if got.Transfer.Status != "declined" {
		t.Fatalf("declined status = %q", got.Transfer.Status)
	}

	// The window closes after 10 minutes; a guest's identity ends after an hour.
	e.clock.Advance(11 * time.Minute)
	anna.call("GET", "/api/visibility", nil, 200, &vis)
	if vis.Until != 0 {
		t.Fatal("guest window still open after 11 minutes")
	}
	e.newDevice("Late").call("POST", "/api/guests", map[string]string{"name": "Late"}, 403, nil)
	anna.call("GET", "/api/devices", nil, 200, nil)
	e.clock.Advance(50 * time.Minute)
	anna.call("GET", "/api/devices", nil, 401, nil)
}

type sentPush struct {
	endpoint string
	msg      push.Message
}

type fakePush struct {
	mu     sync.Mutex
	sent   []sentPush
	status int
}

func (f *fakePush) send(_ context.Context, payload []byte, sub *webpush.Subscription) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var m push.Message
	_ = json.Unmarshal(payload, &m)
	f.sent = append(f.sent, sentPush{endpoint: sub.Endpoint, msg: m})
	if f.status != 0 {
		return f.status, nil
	}
	return http.StatusCreated, nil
}

func (f *fakePush) take() []sentPush {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

func subscription(endpoint string) map[string]any {
	return map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": "BPk3", "auth": "a2V5"}}
}

func TestPushNotifications(t *testing.T) {
	fake := &fakePush{}
	e := newEnvWith(t, map[string]string{
		"PIDROP_VAPID_PUBLIC":  "test-public-key",
		"PIDROP_VAPID_PRIVATE": "test-private-key",
	}, app.Options{PushSend: fake.send})
	mac := e.setupOwner("MacBook")
	phone := e.invite(mac, "iPhone")

	var key struct{ Key string }
	phone.call("GET", "/api/push/key", nil, 200, &key)
	if key.Key != "test-public-key" {
		t.Fatalf("key = %q", key.Key)
	}
	phone.call("POST", "/api/push/subscribe", subscription("http://insecure.example.test/x"), 400, nil)
	phone.call("POST", "/api/push/subscribe", subscription("https://push.example.test/phone"), 204, nil)
	var me struct{ Device struct{ HasPush bool } }
	phone.call("GET", "/api/devices/me", nil, 200, &me)
	if !me.Device.HasPush {
		t.Fatal("hasPush is false after subscribing")
	}

	// The phone's app is closed: the drop arrives as a notification.
	var tr transferResp
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "text", "text": "Dinner at 7"}, 201, &tr)
	e.app.Push.Wait()
	sent := fake.take()
	if len(sent) != 1 || sent[0].endpoint != "https://push.example.test/phone" ||
		sent[0].msg.Title != "Text from MacBook" || sent[0].msg.Body != "Dinner at 7" || sent[0].msg.TransferID != tr.Transfer.ID {
		t.Fatalf("pushes = %+v", sent)
	}

	// With the app open there is no notification: the WebSocket tells it.
	phoneWS := phone.connect()
	phoneWS.expect("presence")
	mac.call("POST", "/api/transfers", map[string]any{"to": phone.id, "kind": "text", "text": "again"}, 201, nil)
	e.app.Push.Wait()
	if sent := fake.take(); len(sent) != 0 {
		t.Fatalf("pushed to an online device: %+v", sent)
	}

	// The sender hears "Delivered" when its own app is closed.
	mac.call("POST", "/api/push/subscribe", subscription("https://push.example.test/mac"), 204, nil)
	phone.call("POST", "/api/transfers/"+tr.Transfer.ID+"/delivered", nil, 204, nil)
	e.app.Push.Wait()
	sent = fake.take()
	if len(sent) != 1 || sent[0].endpoint != "https://push.example.test/mac" || sent[0].msg.Title != "Delivered to iPhone" {
		t.Fatalf("delivered pushes = %+v", sent)
	}

	// A new device asking to join wakes closed owner devices (the phone is open).
	e.newDevice("Laptop").call("POST", "/api/pair/requests", map[string]string{"name": "Laptop"}, 201, nil)
	e.app.Push.Wait()
	sent = fake.take()
	if len(sent) != 1 || sent[0].endpoint != "https://push.example.test/mac" || !strings.Contains(sent[0].msg.Title, "Laptop wants to join") {
		t.Fatalf("pair request pushes = %+v", sent)
	}

	// A subscription the push service says is gone is forgotten.
	fake.status = http.StatusGone
	phone.call("POST", "/api/transfers", map[string]any{"to": mac.id, "kind": "text", "text": "x"}, 201, nil)
	e.app.Push.Wait()
	var macMe struct{ Device struct{ HasPush bool } }
	mac.call("GET", "/api/devices/me", nil, 200, &macMe)
	if macMe.Device.HasPush {
		t.Fatal("an expired subscription was kept")
	}
}

func TestPushOffWithoutKeys(t *testing.T) {
	e := newEnv(t)
	mac := e.setupOwner("MacBook")
	mac.call("GET", "/api/push/key", nil, 404, nil)
	mac.call("POST", "/api/push/subscribe", subscription("https://push.example.test/x"), 404, nil)
}
