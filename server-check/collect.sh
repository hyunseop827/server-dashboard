#!/bin/bash
# 홈서버에 직접 세팅한 값을 모아서 출력한다. 읽기만 하고 아무것도 바꾸지 않는다. sudo도 쓰지 않는다.
# 맥북에서: ssh hyunseop@192.168.0.10 'bash -s' < collect.sh > result.txt
# 개인키, 로그인 정보 파일은 열지 않고, 비밀번호나 토큰처럼 보이는 값은 [가림]으로 바꾼다.
export PATH="$PATH:/usr/sbin:/sbin" LC_ALL=C.UTF-8
cd "$HOME" || exit 1

title() { printf '\n===== %s =====\n' "$1"; }
show() { [ -r "$1" ] && { printf -- '--- %s\n' "$1"; cat -- "$1"; echo; }; }
# 주석과 빈 줄을 뺀 내용만
active() {
  local f
  for f in "$@"; do
    if [ -r "$f" ]; then printf -- '--- %s\n' "$f"; grep -Ev '^[[:space:]]*([#;]|//|$)' "$f"
    elif [ -e "$f" ]; then printf -- '--- %s (권한이 없어 못 읽음)\n' "$f"; fi
  done
}
mask() {
  sed -E \
    -e 's/(passw(or)?d|passphrase|passwd|token|secret|api[_-]?key|credential|psk|authorization|bearer)(["'"'"']?[[:space:]]*[=: ][[:space:]]*).*/\1\3[가림]/I' \
    -e 's#(://[^/:@[:space:]]+:)[^@[:space:]]+@#\1[가림]@#g' \
    -e 's/(sk-|gh[pousr]_|github_pat_|xox[a-z]-|AKIA)[A-Za-z0-9_-]{8,}/[가림]/g'
}

collect() {
  title "시스템"
  . /etc/os-release; echo "$PRETTY_NAME"; cat /etc/debian_version; uname -r
  echo "사용자: $(id)"; echo "로그인 쉘: $(getent passwd "$(id -un)" | cut -d: -f7)"

  title "apt 명령 기록"
  { zcat -f /var/log/apt/history.log.*.gz; cat /var/log/apt/history.log; } 2>/dev/null |
    grep -E '^(Start-Date|Commandline)'

  title "설치 이후 직접 깐 패키지"
  init=/var/log/installer/initial-status.gz
  if [ -r "$init" ]; then
    comm -23 <(apt-mark showmanual | sort -u) <(zcat "$init" | sed -n 's/^Package: //p' | sort -u)
  else
    echo "(설치 직후 목록을 못 읽어서 전체를 보여줌)"; apt-mark showmanual
  fi

  title "apt 저장소"
  active /etc/apt/sources.list /etc/apt/sources.list.d/*

  title "apt 밖에서 깐 프로그램"
  ls -l "$HOME/.local/bin" "$HOME/bin" "$HOME/go/bin" /usr/local/bin /usr/local/sbin /opt 2>/dev/null

  title "홈 폴더"
  ls -la "$HOME"
  find backups -type f 2>/dev/null | sort | head -100
  show packages.txt

  title "쉘 설정: 데비안 기본값과 다른 줄 (+가 직접 넣은 줄)"
  for f in .bashrc .profile .bash_logout; do
    [ -r "$f" ] || { echo "$f 없음"; continue; }
    diff -u "/etc/skel/$f" "$f" && echo "$f: 기본값 그대로"
  done
  for f in .bash_aliases .bash_profile .inputrc .vimrc .vim/vimrc .tmux.conf .nanorc .gitconfig \
           .zshrc .zprofile .hushlogin .selected_editor; do show "$f"; done

  title ".config 파일 목록"
  find .config -type f -printf '%TY-%Tm-%Td %6s %p\n' 2>/dev/null | sort -k3 | head -200

  title ".config 내용 (작은 글자 파일만)"
  find .config -type f -size -16k 2>/dev/null |
    grep -Eiv 'credential|token|secret|hosts\.yml|auth|cookie|\.(key|pem)$|/(gh|rclone|gcloud)/' |
    sort | head -40 | while IFS= read -r f; do grep -Iq . "$f" && show "$f"; done

  title "접속할 때 나오는 인사말"
  show /etc/motd
  ls -l /etc/update-motd.d /etc/profile.d 2>/dev/null
  active /etc/update-motd.d/* /etc/profile.d/*
  grep -n 'login time' /etc/profile /etc/bash.bashrc /etc/issue /etc/issue.net 2>/dev/null

  title "SSH"
  ls -la .ssh 2>/dev/null
  echo "등록된 공개키 이름:"; awk '!/^#/ && NF {print $1, $NF}' .ssh/authorized_keys 2>/dev/null
  active /etc/ssh/sshd_config /etc/ssh/sshd_config.d/*

  title "바뀐 /etc 기본 설정 파일 (5는 내용이 다르다는 뜻)"
  dpkg --verify 2>/dev/null | grep -E ' c /etc/'

  title "설치 이후 수정된 /etc 파일"
  [ -e /var/log/installer ] &&
    find /etc -type f -newer /var/log/installer -printf '%TY-%Tm-%Td %TH:%TM %p\n' 2>/dev/null | sort

  title "주요 시스템 설정"
  active /etc/systemd/logind.conf /etc/systemd/logind.conf.d/* /etc/systemd/sleep.conf \
    /etc/default/console-setup /etc/default/keyboard /etc/default/locale /etc/default/grub \
    /etc/hostname /etc/hosts /etc/network/interfaces /etc/network/interfaces.d/* \
    /etc/sysctl.conf /etc/sysctl.d/* /etc/environment
  timedatectl 2>/dev/null | grep -E 'Time zone|synchronized'

  title "직접 만든 systemd 파일"
  for f in $(find /etc/systemd/system .config/systemd -type f 2>/dev/null); do show "$f"; done

  title "켜져 있는 서비스와 실패한 서비스"
  systemctl list-unit-files --type=service,timer --state=enabled --no-legend --no-pager 2>/dev/null
  echo "실패:"; systemctl --failed --no-legend --no-pager 2>/dev/null
  systemctl is-enabled sleep.target suspend.target hibernate.target 2>/dev/null

  title "열려 있는 포트"
  ss -tuln 2>/dev/null

  title "예약 작업"
  crontab -l 2>/dev/null || echo "없음"

  title "명령 기록"
  echo "(같은 명령은 처음 한 번만)"
  awk '!/^#[0-9]+$/ && NF && !seen[$0]++' .bash_history 2>/dev/null
}

collect 2>&1 | mask
