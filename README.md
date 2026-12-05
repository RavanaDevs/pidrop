# PiDrop

A self-hosted, AirDrop-style way to send files, photos, text and links between
your laptop, your Mac and your phone, all over your own Wi-Fi.

PiDrop runs on a Raspberry Pi (or any Linux box with Docker) on your home
network. Every device uses the same installable web app. The Pi holds each file
until the receiving device collects it, so a sleeping laptop still gets the
file when it wakes up.

> **Status: early development.** Milestones M1 to M3 work: pairing, resumable
> uploads, device bubbles with progress rings, an installable app, the
> Windows and Android share menus, an iPhone and Mac Shortcut, notifications
> while the app is closed, auto-save to a folder, and guest mode. Hardening
> arrives in M4. See the [roadmap](#roadmap).

## What it will do

- **One gesture to send.** Drag a file onto a device on a computer, or pick
  PiDrop from the share sheet on a phone.
- **No prompts between your own devices.** Files from your paired devices
  arrive without an "Accept?" step. Guests always need your OK.
- **Sleeping devices still receive.** The file waits on the Pi and arrives
  when the device next opens the app.
- **Large files resume.** Multi-GB uploads pick up where they stopped after a
  Wi-Fi drop.
- **Stays at home.** Nothing leaves your network except small push
  notification pings. PiDrop is not reachable from the internet.

## How it works

```mermaid
flowchart LR
  subgraph devices [Your devices on home Wi-Fi]
    laptop[Windows laptop]
    mac[Mac]
    phone[Phone]
  end
  subgraph pi [Raspberry Pi or Linux box]
    caddy[Caddy: HTTPS, LAN IP only]
    server[PiDrop server: Go]
    db[(SQLite)]
    disk[(SSD: files, deleted after 24 h)]
  end
  push[Push services]

  laptop & mac & phone --> caddy --> server
  server --> db
  server --> disk
  server -. push pings only .-> push
```

Every device talks only to the server. Caddy gets a real certificate for a
name you own through a DNS challenge, so no port is ever opened to the
internet. The Go server keeps records in SQLite and file bytes on disk, and
serves the React web app from the same binary.

## Requirements

- A Raspberry Pi 4 (or any Linux machine) with Docker, on your home network.
  An SSD is strongly recommended over the SD card.
- A domain whose DNS is hosted somewhere Caddy has a DNS plugin for. The
  setup guide uses Cloudflare.
- A way to point the PiDrop name at the server's LAN address: dnsmasq,
  Pi-hole, AdGuard Home, or your router's local DNS.

## Getting started

Follow [docs/pi-setup.md](docs/pi-setup.md). In short:

1. Put the data on an SSD, point a name you own at the server's LAN address,
   and give Caddy a Cloudflare token so it can get a certificate.
2. Copy `deploy/` to the server, fill in `deploy/.env`, and run
   `docker compose up -d`.
3. Open the setup link from `docker compose logs pidrop` on your first
   device. Add the rest from there: phones scan a QR code, laptops show a
   4-digit code you allow.
4. Install PiDrop on each device (Settings in the app says how), so it
   appears in the share menu on Windows and Android. On iPhone and Mac, build
   the [Send to PiDrop Shortcut](docs/shortcut.md).

## Development

You need Go (see `go.mod`), Node.js LTS, and Docker.

```bash
make setup   # tooling, git hooks, web dependencies
make dev     # server + web app with live reload at http://localhost:5173
make test    # Go and web tests
```

`make dev` prints a setup link; open it to make your browser the first device.
To try a second device, open the app at `http://127.0.0.1:5173` (a different
host, so a separate cookie) and pair it. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Roadmap

| Milestone | What it delivers | Gate |
| --- | --- | --- |
| M0 · Foundations | Repository, CI, storage, local DNS, Caddy with a certificate | HTTPS padlock on every device, CI green |
| M1 · Core send and receive | Pairing, live device list, resumable uploads, inbox, text | A 2 GB file resumes after a Wi-Fi drop |
| M2 · AirDrop feel | Device bubbles, progress rings, auto-accept, share menus, iPhone Shortcut | A first-time user sends a photo unaided |
| M3 · Background and guests | Push notifications, auto-save folder, guest mode, Mac Quick Action | A closed laptop is notified and saves |
| M4 · Hardening | Limits, security headers, device revoke, backups, full test pass | A week of daily use with no manual fixes |
| M5 · Extras | Streaming relay, desktop tray helper, clipboard hotkey, install script | When needed |

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) for the dev
setup, the commit message rules and the pull request flow.

## Security

Please report vulnerabilities privately. See [SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
