# PiDrop

A self-hosted, AirDrop-style way to send files, photos, text and links between
your laptop, your Mac and your phone, all over your own Wi-Fi.

PiDrop runs on a Raspberry Pi (or any Linux box with Docker) on your home
network. Every device uses the same installable web app. The Pi holds each file
until the receiving device collects it, so a sleeping laptop still gets the
file when it wakes up.

> **Status: early development.** The repository is at milestone M0
> (foundations): repository tooling, CI, and an HTTPS front door on the LAN.
> There is no app to install yet. See the [roadmap](#roadmap).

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

The app itself arrives in milestone M1. Today you can set up the server side:
storage, DNS and HTTPS. Follow [docs/pi-setup.md](docs/pi-setup.md).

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
