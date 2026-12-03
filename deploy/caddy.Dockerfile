# Caddy with the Cloudflare DNS module, for the DNS-01 certificate challenge.
# For another DNS provider, swap the module (see docs/pi-setup.md).
FROM caddy:2-builder AS build
RUN xcaddy build --with github.com/caddy-dns/cloudflare

FROM caddy:2
COPY --from=build /usr/bin/caddy /usr/bin/caddy
