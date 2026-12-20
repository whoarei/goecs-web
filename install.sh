#!/bin/sh
set -eu
cd "$(dirname "$0")"
test "$(id -u)" = 0 || { echo "Run as root"; exit 1; }
if [ ! -f goecs-web ]; then
 CGO_ENABLED=0 go build -trimpath -o goecs-web.tmp .
 mv goecs-web.tmp goecs-web
fi
if [ ! -f goecs ]; then sh engine.sh; fi
install -d /opt/goecs-web
for f in goecs goecs-web; do
 install -m755 "$f" "/opt/goecs-web/$f.new"
 mv "/opt/goecs-web/$f.new" "/opt/goecs-web/$f"
done
if [ ! -f /etc/goecs-web.env ]; then
 (umask 077; echo "WEB_PASSWORD=$(openssl rand -hex 20)" > /etc/goecs-web.env)
fi
cat >/etc/systemd/system/goecs-web.service <<'EOF'
[Unit]
Description=GoECS Web
After=network-online.target
[Service]
DynamicUser=yes
StateDirectory=goecs-web
WorkingDirectory=/var/lib/goecs-web
Environment=PATH=/opt/goecs-web:/usr/local/bin:/usr/bin:/bin
Environment=HOME=/var/lib/goecs-web
EnvironmentFile=/etc/goecs-web.env
ExecStart=/opt/goecs-web/goecs-web
Restart=on-failure
UMask=0077
[Install]
WantedBy=multi-user.target
EOF
systemctl daemon-reload
systemctl enable goecs-web
systemctl restart goecs-web
systemctl is-active goecs-web
echo "127.0.0.1:8787 · admin · password in /etc/goecs-web.env"
