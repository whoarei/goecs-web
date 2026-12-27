#!/bin/sh
set -eu
cd "$(dirname "$0")"
test "$(id -u)" = 0 || { echo "Run as root"; exit 1; }
if [ ! -f goecs-web ]; then
 sh build-clients.sh
 CGO_ENABLED=0 go build -trimpath -o goecs-web.tmp .
 mv goecs-web.tmp goecs-web
fi
if [ ! -f goecs ]; then sh engine.sh; fi
sh librespeed.sh
install -d /opt/goecs-web
for f in goecs goecs-web speedtest-backend ip2region_v4.xdb ip2region_v6.xdb; do
 mode=755
 case "$f" in *.xdb) mode=644;; esac
 install -m"$mode" "$f" "/opt/goecs-web/$f.new"
 mv "/opt/goecs-web/$f.new" "/opt/goecs-web/$f"
done
if [ ! -f /etc/goecs-web.env ]; then
 (
  umask 077
  password=$(openssl rand -hex 20)
  sed '/^WEB_PASSWORD=/d' env.example > /etc/goecs-web.env
  printf 'WEB_PASSWORD=%s\n' "$password" >> /etc/goecs-web.env
 )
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
echo "GoECS Web · access settings in /etc/goecs-web.env"
