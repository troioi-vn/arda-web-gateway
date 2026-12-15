#!/usr/bin/env bash
# SSH arguments intentionally expand locally from fixed or validated names.
# shellcheck disable=SC2029
# Deploy the committed terminal to a dedicated loopback port behind existing NGINX.
set -euo pipefail
cd "$(dirname "$0")/.."
target=${1:?usage: scripts/apply.sh SSH_TARGET DOMAIN}
domain=${2:?domain required}
[[ $domain =~ ^[a-z0-9][a-z0-9.-]*[a-z0-9]$ && $domain != *..* ]] || exit 2
# Optional Umami page views. Unset, the page loads nothing from other origins.
umami_origin=${UMAMI_ORIGIN:-}
umami_id=${UMAMI_WEBSITE_ID:-}
if [[ -n $umami_origin$umami_id ]]; then
    [[ $umami_origin =~ ^https://[a-z0-9.-]+$ && $umami_id =~ ^[0-9a-f-]{36}$ ]] || {
        echo 'Set both UMAMI_ORIGIN (https://host) and UMAMI_WEBSITE_ID (UUID)' >&2; exit 2; }
fi
[[ -z $(git status --porcelain) ]] || { echo 'Commit changes before building' >&2; exit 1; }
sha=$(git rev-parse HEAD)
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
make test
(cd backend && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o "$stage/gateway" ./cmd/gateway)
cp -R frontend/dist "$stage/dist"
cp deploy/arda-web-gateway.service "$stage/"
if [[ -n $umami_id ]]; then
    tag="<script defer src=\"$umami_origin/script.js\" data-website-id=\"$umami_id\" data-domains=\"$domain\"></script>"
    sed -i "s|</head>|$tag</head>|" "$stage/dist/index.html"
    grep -qF "$tag" "$stage/dist/index.html"
fi
sed "s/__DOMAIN__/$domain/g; s|__ANALYTICS__|${umami_origin:+ $umami_origin}|g" deploy/nginx.conf > "$stage/nginx.conf"
cat > "$stage/public.env" <<ENV
APP_HOST=127.0.0.1
APP_PORT=8787
APP_STATIC_DIR=/opt/arda-web-gateway/current/dist
APP_PUBLIC_ORIGIN=https://$domain
APP_BUILD_VERSION=public
APP_BUILD_COMMIT=$sha
ENV

# The remote install uses a fresh directory so a failed upload cannot touch current.
root=/opt/arda-web-gateway
release=$(ssh "$target" "sudo -n install -d $root/releases && sudo -n mktemp -d $root/releases/$sha.XXXXXXXX")
[[ $release =~ ^$root/releases/${sha}[.][a-zA-Z0-9]{8}$ ]] || exit 1
tar -C "$stage" -czf - . | ssh "$target" "sudo -n tar --no-same-owner -xzf - -C $release"
ssh "$target" "sudo -n bash -s -- $root $release $domain $sha" <<'REMOTE'
set -euo pipefail
root=$1 release=$2 domain=$3 sha=$4
service=arda-web-gateway.service
vhost=/etc/nginx/conf.d/$domain.conf
test -s "/etc/letsencrypt/live/$domain/fullchain.pem"
chmod -R a+rX "$release"
cd "$root"
ln -s "$release" "$release/activate"
mv -Tf "$release/activate" current
install -m 0644 current/$service /etc/systemd/system/
systemctl daemon-reload
systemctl enable "$service"
systemctl restart "$service"
curl -fsS --retry 5 --retry-connrefused --retry-delay 1 -H "Host: $domain" http://127.0.0.1:8787/api/v0/health | grep -F "$sha"
if test -f "$vhost"; then cp "$vhost" "$release/previous.conf"; fi
install -m 0644 current/nginx.conf "$vhost"
if ! nginx -t; then
    if test -f "$release/previous.conf"; then cp "$release/previous.conf" "$vhost"; else rm "$vhost"; fi
    exit 1
fi
systemctl reload nginx
REMOTE
curl -fsS --retry 4 --retry-all-errors --retry-delay 2 "https://$domain/api/v0/health" | grep -F "$sha"
