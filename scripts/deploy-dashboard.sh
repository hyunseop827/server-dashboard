#!/bin/sh
# 맥북에서 실행한다. 대시보드를 빌드해서 홈서버에 복사하고 tmux 안에서 켠다.
# 이미 켜져 있으면 끄고 새것으로 바꾼다.
set -e
cd "$(dirname "$0")/.."
server=hyunseop@192.168.0.10

GOOS=linux GOARCH=amd64 go build -o bin/dashboard ./cmd/dashboard
scp bin/dashboard "$server:dashboard.new" # 켜져 있는 파일에는 덮어쓸 수 없어서 다른 이름으로 보낸다

ssh "$server" '
  tmux kill-session -t =dashboard 2>/dev/null
  mv dashboard.new dashboard
  tmux new-session -d -s dashboard ./dashboard
  sleep 1
  if tmux has-session -t =dashboard; then
    echo "대시보드를 켰어요."
  else
    echo "켜지지 않았어요. 홈서버에서 ./dashboard 를 직접 실행하면 이유가 나와요."
    exit 1
  fi'

echo "보려면 다음을 실행하고 http://localhost:8080 을 여세요."
echo "  ssh -L 8080:127.0.0.1:8080 $server"
