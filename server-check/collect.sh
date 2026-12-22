#!/bin/bash
# Prints the settings that were made by hand on the home server. It only reads, and does not use sudo.
# On the Mac: ssh hyunseop@192.168.0.10 'bash -s' < collect.sh > result.txt
# It does not open private keys or login files. What looks like a password or token becomes [hidden].
export PATH="$PATH:/usr/sbin:/sbin" LC_ALL=C.UTF-8
cd "$HOME" || exit 1

title() { printf '\n===== %s =====\n' "$1"; }
show() { [ -r "$1" ] && { printf -- '--- %s\n' "$1"; cat -- "$1"; echo; }; }
# Only the lines that are not empty and not a comment
active() {
  local f
  for f in "$@"; do
    if [ -r "$f" ]; then printf -- '--- %s\n' "$f"; grep -Ev '^[[:space:]]*([#;]|//|$)' "$f"
    elif [ -e "$f" ]; then printf -- '--- %s (no permission to read it)\n' "$f"; fi
  done
}
mask() {
  sed -E \
    -e 's/(passw(or)?d|passphrase|passwd|token|secret|api[_-]?key|credential|psk|authorization|bearer)(["'"'"']?[[:space:]]*[=: ][[:space:]]*).*/\1\3[hidden]/I' \
    -e 's#(://[^/:@[:space:]]+:)[^@[:space:]]+@#\1[hidden]@#g' \
    -e 's/(sk-|gh[pousr]_|github_pat_|xox[a-z]-|AKIA)[A-Za-z0-9_-]{8,}/[hidden]/g'
}

collect() {
  title "System"
  . /etc/os-release; echo "$PRETTY_NAME"; cat /etc/debian_version; uname -r
  echo "user: $(id)"; echo "login shell: $(getent passwd "$(id -un)" | cut -d: -f7)"

  title "apt commands"
  { zcat -f /var/log/apt/history.log.*.gz; cat /var/log/apt/history.log; } 2>/dev/null |
    grep -E '^(Start-Date|Commandline)'

  title "Packages added after the installation"
  init=/var/log/installer/initial-status.gz
  if [ -r "$init" ]; then
    comm -23 <(apt-mark showmanual | sort -u) <(zcat "$init" | sed -n 's/^Package: //p' | sort -u)
  else
    echo "(cannot read the list from the installation, so this shows all of them)"; apt-mark showmanual
  fi

  title "apt sources"
  active /etc/apt/sources.list /etc/apt/sources.list.d/*

  title "Programs installed without apt"
  ls -l "$HOME/.local/bin" "$HOME/bin" "$HOME/go/bin" /usr/local/bin /usr/local/sbin /opt 2>/dev/null

  title "Home folder"
  ls -la "$HOME"
  find backups -type f 2>/dev/null | sort | head -100
  show packages.txt

  title "Shell settings: lines that differ from the Debian default (+ was added by hand)"
  for f in .bashrc .profile .bash_logout; do
    [ -r "$f" ] || { echo "$f: not there"; continue; }
    diff -u "/etc/skel/$f" "$f" && echo "$f: same as the default"
  done
  for f in .bash_aliases .bash_profile .inputrc .vimrc .vim/vimrc .tmux.conf .nanorc .gitconfig \
           .zshrc .zprofile .hushlogin .selected_editor; do show "$f"; done

  title "Files in .config"
  find .config -type f -printf '%TY-%Tm-%Td %6s %p\n' 2>/dev/null | sort -k3 | head -200

  title "Contents of .config (only small text files)"
  find .config -type f -size -16k 2>/dev/null |
    grep -Eiv 'credential|token|secret|hosts\.yml|auth|cookie|\.(key|pem)$|/(gh|rclone|gcloud)/' |
    sort | head -40 | while IFS= read -r f; do grep -Iq . "$f" && show "$f"; done

  title "Welcome message"
  show /etc/motd
  ls -l /etc/update-motd.d /etc/profile.d 2>/dev/null
  active /etc/update-motd.d/* /etc/profile.d/*
  grep -n 'login time' /etc/profile /etc/bash.bashrc /etc/issue /etc/issue.net 2>/dev/null

  title "SSH"
  ls -la .ssh 2>/dev/null
  echo "names of the public keys:"; awk '!/^#/ && NF {print $1, $NF}' .ssh/authorized_keys 2>/dev/null
  active /etc/ssh/sshd_config /etc/ssh/sshd_config.d/*

  title "Changed default files in /etc (5 means that the contents differ)"
  dpkg --verify 2>/dev/null | grep -E ' c /etc/'

  title "Files in /etc changed after the installation"
  [ -e /var/log/installer ] &&
    find /etc -type f -newer /var/log/installer -printf '%TY-%Tm-%Td %TH:%TM %p\n' 2>/dev/null | sort

  title "Main system settings"
  active /etc/systemd/logind.conf /etc/systemd/logind.conf.d/* /etc/systemd/sleep.conf \
    /etc/default/console-setup /etc/default/keyboard /etc/default/locale /etc/default/grub \
    /etc/hostname /etc/hosts /etc/network/interfaces /etc/network/interfaces.d/* \
    /etc/sysctl.conf /etc/sysctl.d/* /etc/environment
  timedatectl 2>/dev/null | grep -E 'Time zone|synchronized'

  title "systemd files made by hand"
  for f in $(find /etc/systemd/system .config/systemd -type f 2>/dev/null); do show "$f"; done

  title "Services that are enabled or failed"
  systemctl list-unit-files --type=service,timer --state=enabled --no-legend --no-pager 2>/dev/null
  echo "failed:"; systemctl --failed --no-legend --no-pager 2>/dev/null
  systemctl is-enabled sleep.target suspend.target hibernate.target 2>/dev/null

  title "Open ports"
  ss -tuln 2>/dev/null

  title "Scheduled jobs"
  crontab -l 2>/dev/null || echo "none"

  title "Command history"
  echo "(each command only once)"
  awk '!/^#[0-9]+$/ && NF && !seen[$0]++' .bash_history 2>/dev/null
}

collect 2>&1 | mask
