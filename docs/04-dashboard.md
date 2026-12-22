# 대시보드

홈서버 상태를 두 곳에 보여 준다. 보기만 할 수 있고, 서버를 조작하는 기능은 없다.

- **노트북 화면**: 노트북을 켜면 로그인 창 대신 바로 뜬다.
- **맥북 브라우저**: SSH로 이어서 본다.

상태: 두 번째 버전 (2026-12-22). 실제 노트북에서 부팅하면 저절로 뜨는 것까지 확인했다.

## 처음 한 번 설치하기

1. 맥북에서 코드를 홈서버로 보낸다.

```
rsync -av --exclude bin ~/Developer/Projects/homeserver hyunseop@192.168.0.10:developer/
```

2. 홈서버에서 빌드한다. 도구가 없으면 먼저 `sudo apt install golang rsync tmux`

```
cd ~/developer/homeserver
go build -o bin/dashboard ./cmd/dashboard
```

3. `tmux`에 켜 둔 첫 버전이 있으면 끈다. 두 개가 같은 포트를 쓸 수 없다.

```
tmux kill-session -t dashboard
```

4. 부팅할 때마다 켜지도록 systemd에 등록한다. 지금도 바로 켜진다.

```
sudo cp systemd/dashboard.service /etc/systemd/system/
sudo systemctl enable --now dashboard
```

노트북 화면이 계속 까맣다면 `sudo journalctl -u dashboard`에 이유가 나온다.

## 코드를 고친 뒤

위의 1번과 2번을 다시 하고, 새것으로 바꿔 켠다.

```
sudo systemctl restart dashboard
```

## 보기

**노트북**: 켜면 바로 보인다. 직접 로그인하려면 `Ctrl+Alt+F2`, 대시보드로 돌아오려면 `Ctrl+Alt+F1`을 누른다.

**맥북**: 아래를 켜 두고 브라우저에서 `http://localhost:8080`을 연다. 터널이 완성되면 주소만 `home`으로 바꾼다.

```
ssh -L 8080:127.0.0.1:8080 hyunseop@192.168.0.10
```

| 표시 | 뜻 |
|---|---|
| 온라인 (초록) | 이상 없음 |
| 오류 (주황) | 아래 중 하나. 이유가 옆에 나온다. 실패한 서비스가 있음, CPU 95°C 또는 SSD 80°C 이상, 메모리나 디스크가 90% 넘게 참, 전원이 빠짐, 대시보드의 버그 |
| 오프라인 (빨강) | 맥북에서는 홈서버가 답하지 않음. 꺼졌을 수도 있고 SSH만 끊겼을 수도 있다. 노트북 화면에서는 네트워크가 끊김 |

노트북 화면은 영어로 나온다(`ONLINE`, `ERROR`, `OFFLINE`). 리눅스 콘솔에는 한글 글꼴이 없기 때문이다. 명령에 섞인 한글은 `?`로 보인다.

## 관리하는 명령

| 하고 싶은 것 | 홈서버에서 실행 |
|---|---|
| 돌고 있는지 보기 | `systemctl status dashboard` |
| 기록 보기 | `sudo journalctl -u dashboard` |
| 실패한 서비스 보기 | `systemctl --failed` |
| 그만 쓰고 로그인 창으로 되돌리기 | `sudo systemctl disable --now dashboard` 다음에 `sudo systemctl start getty@tty1` |

## 동작

```
/proc, /sys, tmux ──▶ dashboard ──▶ 노트북 화면
                          └───────▶ 맥북 브라우저
```

상태는 2초마다 읽는다. 노트북 화면은 1초마다 다시 그리고, 브라우저는 2초마다 물어본다. 최근 10분은 그래프용으로 메모리에 보관한다. 파일에 저장하는 것은 없어서, 끄면 사라진다.

| 코드 | 하는 일 |
|---|---|
| `internal/status/` | 상태 읽기, 오류 찾기 |
| `internal/screen/` | 노트북 화면에 글자로 그리기 |
| `cmd/dashboard/main.go` | 시작하는 곳, 웹 서버 |
| `cmd/dashboard/web/` | 웹 화면 (HTML, CSS, JavaScript). 빌드하면 실행 파일 안에 들어감 |
| `systemd/dashboard.service` | 부팅할 때 켜는 설정 |

## 어디서 읽나

리눅스는 상태를 파일처럼 보여 준다. 오른쪽 명령을 홈서버에서 쳐 보면 대시보드가 읽는 값을 그대로 볼 수 있다.

| 보여 주는 것 | 읽는 곳 | 직접 보기 |
|---|---|---|
| CPU 사용률 | `/proc/stat` | `grep cpu /proc/stat` |
| 부하 | `/proc/loadavg` | `cat /proc/loadavg` |
| 메모리 | `/proc/meminfo` | `head -3 /proc/meminfo` |
| 디스크 | 커널에 직접 물어봄 (`statfs`) | `df -h /` |
| 온도 | `/sys/class/hwmon` | `grep . /sys/class/hwmon/*/name /sys/class/hwmon/*/temp1_input` |
| 배터리 | `/sys/class/power_supply` | `grep . /sys/class/power_supply/BAT*/capacity` |
| IP, 공유기 | 커널에 직접 물어봄, `/proc/net/route` | `ip a`, `ip route` |
| SSH 접속 | `/proc/net/tcp`, `/proc/번호/environ` | `ss -tn sport = :22` |
| 프로세스 | `/proc/번호/stat` | `cat /proc/self/stat` |
| tmux | `tmux` 명령 | `tmux list-panes -a` |
| 실패한 서비스 | `systemctl` 명령 | `systemctl --failed` |

- **CPU 사용률은 어디에도 적혀 있지 않다.** 켜진 뒤로 일한 시간만 쌓여 있다. 2초 간격으로 두 번 읽고 그 차이로 계산한다. 네트워크 속도도 같은 방법이다.
- **CPU 막대는 스레드마다 하나다.** i5-10210U는 코어 4개가 스레드를 2개씩 돌려서 8개다. `htop`과 같다.
- **프로세스의 CPU는 스레드 하나를 다 쓰면 100%다.** 여러 개를 쓰면 100%를 넘는다. 이것도 `htop`과 같다.
- **메모리는 `MemFree`가 아니라 `MemAvailable`로 계산한다.** 리눅스는 남는 메모리를 파일 보관에 쓰고, 필요하면 바로 비운다.
- **SSH의 "화면 없는 연결"은 프로그램을 켜지 않은 접속이다.** `ssh -N`으로 포트만 이어 두었거나 로그인하는 중이다.

## 정한 것

| 결정 | 이유 |
|---|---|
| systemd로 켜기 | 부팅하면 자동으로 켜지고, 멈추면 3초 뒤에 다시 켜진다 |
| 노트북 화면은 tty1 | 부팅하면 처음 보이는 화면이다. tty0은 화면 하나의 이름이 아니라 "지금 보이는 화면"을 뜻한다 |
| 서비스 파일은 `/etc`에 복사하기 | systemd는 이 파일을 root로 읽는다. 링크로 이어 두면 일반 계정이 root 권한을 얻을 수 있다 |
| 홈서버에서 빌드하기 | 나중에 홈서버에서 Claude Code로 바로 고치기 위해서다 |
| 언어는 Go | 같은 기능을 C로도 짜서 재 봤다. C는 메모리 2MB에 201줄, Go는 13MB에 107줄이다. 메모리 16GB에서는 차이가 의미 없고, Go에는 웹 서버가 들어 있다 |
| 웹 페이지는 `127.0.0.1`에서만 열기 | 실행 중인 명령이 모두 보이므로, SSH로 들어올 수 있는 사람만 봐야 한다 |
| 주소가 `localhost`일 때만 답하기 | 다른 웹사이트가 맥북 브라우저를 통해 몰래 읽는 것을 막는다 |
| 일반 계정으로 실행 | 필요한 정보를 모두 root 없이 읽을 수 있다 |
| 외부 라이브러리 없음 | Go 기본 기능만으로 충분하다 |

## 확인한 것

가상 컴퓨터(Ubuntu 25.10, systemd 257, Go 1.24)를 부팅해서 확인했다.

- 부팅하면 노트북 화면에 저절로 뜬다. 강제로 끄면 몇 초 뒤에 다시 켜진다.
- 네트워크를 끊으면 오프라인, 서비스를 실패시키거나 전원을 빼면 오류로 바뀐다.
- `Ctrl+Alt+F2`로 로그인할 수 있고, 대시보드 화면에서 키보드를 눌러도 망가지지 않는다.
- 켜져 있는 동안 새로 빌드해도 되고, `restart`하면 새것으로 바뀐다.

첫 버전 때는 시험용 리눅스에서 아래를 확인했다.

- 터미널, `tmux`, SFTP, 포트 연결로 접속한 SSH 네 개가 모두 맞게 보였다.
- 메모리와 디스크가 `free`, `df`의 값과 같았다.
- 다른 기기에서 `192.168.0.10:8080`으로는 열리지 않았다.

온도, 배터리, 와이파이 세기는 가짜 장치와 파일로만 확인했다. 노트북마다 이름이 다를 수 있으니 실제 홈서버에서 봐야 한다.

## 아직 없는 것

- 바깥 IP: 6단계에서 `home_agent`가 알아낸 값을 보여 준다.
- 터널 상태(직통인지 중계인지, 속도): 7단계 이후
