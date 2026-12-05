# Server setup: storage, DNS, HTTPS and PiDrop

This guide prepares the machine that runs PiDrop. It is written for a
Raspberry Pi 4 that is also the home router, but any Linux box on your LAN
with Docker works the same way.

At the end, every device on your Wi-Fi opens `https://drop.example.com` and
sees PiDrop with a padlock and no warning, while the same address does not
answer from outside your network.

Replace these example values with your own everywhere below:

| Example | What it is |
| --- | --- |
| `drop.example.com` | The name devices open. Use a subdomain of a domain you own. |
| `192.168.1.1` | The server's address on the network your devices join. |

## Before you start

- Docker Engine with the Compose plugin. On Raspberry Pi OS, follow Docker's
  install guide for Debian.
- A USB 3 SSD. Files and the database go there, never on the SD card.
- A domain whose DNS is hosted on Cloudflare. For another DNS provider, see
  [Other DNS providers](#other-dns-providers).

## 1. Storage on a USB 3 SSD

Plug the SSD into a blue USB 3 port, then find its device name:

```bash
lsblk -o NAME,SIZE,MODEL,FSTYPE,MOUNTPOINT
```

> **Warning:** formatting erases the disk. Check that `/dev/sda` below really
> is the SSD and holds nothing you need.

If the disk has no partition yet, create one first:

```bash
sudo parted /dev/sda --script mklabel gpt mkpart pidrop ext4 0% 100%
```

Format, mount, and hand the folder to PiDrop:

```bash
sudo mkfs.ext4 -L pidrop /dev/sda1
sudo mkdir -p /srv/pidrop
echo 'LABEL=pidrop /srv/pidrop ext4 defaults,noatime,nofail 0 2' | sudo tee -a /etc/fstab
sudo mount -a
sudo chown -R 65532:65532 /srv/pidrop   # the nonroot user in the PiDrop image
```

PiDrop creates its own folders inside: `db/` for the database and `files/`
for uploads, each named by an id, never by the sender's file name.

`nofail` lets the machine boot even if the SSD is unplugged. Since this
machine is also the router, that matters.

Consider moving Docker's data root to the SSD as well, to spare the SD card
from image layers and logs.

## 2. Cloudflare API token

Caddy proves you own the domain by writing a DNS record (the DNS-01
challenge), so no port on the server is opened to the internet.

1. In the Cloudflare dashboard, open **My Profile > API Tokens > Create Token**.
2. Start from **Edit zone DNS**.
3. Under **Zone Resources**, include **only** the one zone you use for PiDrop.
4. Create the token and keep it for step 4. It is shown once.

## 3. DNS, in two places

**Local record.** Point the name at the server's LAN address. With dnsmasq,
create `/etc/dnsmasq.d/pidrop.conf`:

```
address=/drop.example.com/192.168.1.1
```

```bash
sudo systemctl restart dnsmasq
```

If your network runs Pi-hole, AdGuard Home or a router with local DNS
instead, add the same record there.

**Public fallback.** Some devices skip your local DNS: iCloud Private Relay on
the iPhone, Private DNS on Android, and Secure DNS in Chrome and Edge. For
them, add a public record in Cloudflare:

| Type | Name | Content | Proxy status |
| --- | --- | --- | --- |
| A | `drop` | `192.168.1.1` | DNS only (grey cloud) |

A private address in public DNS is harmless: it only leads anywhere from
inside your own network.

## 4. Caddy and PiDrop

Copy the `deploy/` folder to the server, at `/opt/pidrop`. From a clone of
this repository on your laptop, with an SSH alias `pi` for the server:

```bash
ssh pi 'sudo mkdir -p /opt/pidrop && sudo chown "$USER" /opt/pidrop'
make deploy-config PI=pi
```

On the server, create the `.env` file from the example and fill it in:

```bash
cd /opt/pidrop
cp .env.example .env
chmod 600 .env
nano .env      # PIDROP_DOMAIN, LAN_IP, ACME_EMAIL, CF_API_TOKEN
```

Start both containers. Compose builds Caddy with the Cloudflare module (a
few minutes on a Pi, the first time) and pulls the PiDrop image named by
`PIDROP_IMAGE`:

```bash
docker compose up -d --build
docker compose logs -f caddy   # wait for "certificate obtained successfully"
```

Until the first release is published to GHCR, build the image on your laptop
and copy it over instead. From the repository:

```bash
make deploy PI=pi   # builds linux/arm64, loads it on the Pi, restarts PiDrop
```

Caddy publishes its ports on `LAN_IP` only. Docker writes its own iptables
rules and bypasses ufw, so this binding is the real protection. Compose
refuses to start if `LAN_IP` is empty, rather than listen on every interface.

## 5. Check it

- [ ] On each device (laptop, Mac, phone), open
      `https://drop.example.com/healthz`. It must show `"status":"ok"` with a
      padlock and no warning.
- [ ] On the server, `sudo ss -tlnp | grep -E ':(80|443) '` shows the LAN IP,
      not `0.0.0.0`.
- [ ] From outside your network (a phone on mobile data, with Wi-Fi off), the
      same address must not connect.
- [ ] Record a Wi-Fi speed baseline before tuning anything (below).

**Wi-Fi baseline with iperf3.** On the server:

```bash
sudo apt install iperf3
iperf3 -s
```

From the laptop, test both directions for 20 seconds each:

```bash
iperf3 -c 192.168.1.1 -t 20
iperf3 -c 192.168.1.1 -t 20 -R
```

On a phone, use any iperf3 client app with the same address. Write the
numbers down: they are the ceiling for every PiDrop transfer.

## 6. Pair your devices

On first start PiDrop logs a one-time setup link:

```bash
docker compose logs pidrop | grep -i "setup link"
```

1. Open that link on your laptop. It becomes your first device, and the link
   stops working. If it expired (after 24 hours) or got lost, print a fresh
   one with `docker compose exec pidrop /pidrop setup-link`.
2. **Phone:** on the laptop, tap **Add device** and scan the QR code with the
   phone's camera. It is paired at once.
3. **Another computer:** open `https://drop.example.com` on it. It shows a
   4-digit code; every open paired device asks "Allow ... to join?" with the
   same code. Tap **Allow**.

On an iPhone, add PiDrop to the Home Screen (Share, then Add to Home Screen)
and pair from the Home Screen app: its storage is kept apart from Safari's.

## 7. Notifications

Notifications tell a device about a drop while PiDrop is closed. They need
a key pair, made once. On the server:

```bash
cd /opt/pidrop
docker compose run --rm --entrypoint /pidrop pidrop vapid-keys
```

Paste the two lines it prints (`VAPID_PUBLIC=...`, `VAPID_PRIVATE=...`) into
`.env`, then restart PiDrop:

```bash
docker compose up -d pidrop
```

Never change these keys afterwards: new keys silently break every device's
notifications until it turns them on again.

Then, on each device, open **Settings › Notifications › Turn on**. On an
iPhone this works in the Home Screen app, on iOS 16.4 or later. On Windows,
Edge must be allowed to run in the background for notifications to arrive
while it is closed.

Only a small encrypted ping leaves your network, through the push service of
the device's browser (Apple, Google or Microsoft). The file itself stays on
the Pi until the device collects it.

## 8. Auto-save and guests

- **Auto-save (Chrome and Edge on a computer):** Settings › Saving received
  files › Choose folder. Pick or make a PiDrop folder in Downloads. Files
  from your own devices then save there by themselves, including ones that
  arrived while the computer was closed. A second file with the same name
  becomes "name (2)".
- **Guests:** Settings › Guests › Everyone for 10 minutes. For those 10
  minutes, anyone on your Wi-Fi who opens the PiDrop address can join as a
  guest for an hour. Guests see only your devices, and you accept or decline
  everything they send.

## Other DNS providers

Caddy has DNS modules for most providers; the list is at
[caddyserver.com/docs/modules](https://caddyserver.com/docs/modules/) under
`dns.providers`. To switch from Cloudflare:

1. In `deploy/caddy.Dockerfile`, replace
   `github.com/caddy-dns/cloudflare` with your provider's module.
2. In `deploy/Caddyfile`, replace the `dns cloudflare {env.CF_API_TOKEN}` line
   with the syntax from that module's README.
3. Pass the provider's credentials through `deploy/.env` and the
   `environment:` list in `deploy/docker-compose.yml`.
