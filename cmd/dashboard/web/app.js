// 2초마다 홈서버에 상태를 물어보고 화면의 빈칸을 채운다.

const $ = (id) => document.getElementById(id);

// el("td", "mono", "vim") 은 <td class="mono">vim</td> 을 만든다.
// append에 넣은 글자는 항상 글자로만 보인다. 명령이나 tmux 제목에 HTML이 섞여 있어도 실행되지 않는다.
function el(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...children);
  return node;
}

/* 숫자를 읽기 좋게 바꾸기 */

function bytes(n) {
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return (i === 0 || n >= 100 ? Math.round(n) : n.toFixed(1)) + units[i];
}

function duration(seconds) {
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  const days = Math.floor(hours / 24);
  if (days) return `${days}일 ${hours % 24}시간`;
  if (hours) return `${hours}시간 ${minutes % 60}분`;
  if (minutes) return `${minutes}분`;
  return `${Math.floor(seconds)}초`;
}

const percent = (n) => `${Math.round(n)}%`;
const degrees = (n) => `${Math.round(n)}°C`;

/* 최근 10분 그래프. 가장 최근 값이 오른쪽 끝이다. */

const SLOTS = 300; // 서버가 보관하는 개수 (status.go의 historySize)
const GAP = 2; // 점 사이의 간격 (초)

function makeTrend(name, key, min, max, format) {
  const svg = $(`${name}-trend`);
  const note = $(`${name}-note`);
  const shape = (tag, className) => {
    const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
    node.setAttribute("class", className);
    svg.append(node);
    return node;
  };
  svg.setAttribute("viewBox", `0 0 ${SLOTS - 1} 100`);
  svg.setAttribute("preserveAspectRatio", "none");
  const floor = shape("path", "floor");
  const area = shape("path", "area");
  const line = shape("path", "line");
  const cursor = shape("path", "cursor");
  floor.setAttribute("d", `M0 100H${SLOTS - 1}`);

  let points = [];
  let caption = "";
  let pointer = null; // 마우스가 있는 곳. 왼쪽 끝이 0, 오른쪽 끝이 1

  // 마우스를 올리면 설명 대신 그 시각의 값을 보여 준다.
  function describe() {
    const first = SLOTS - points.length;
    const slot = pointer === null ? -1 : Math.round(pointer * (SLOTS - 1));
    const point = points[slot - first];
    cursor.setAttribute("d", point ? `M${slot} 0V100` : "");
    if (point) {
      const ago = (SLOTS - 1 - slot) * GAP;
      note.textContent = `${ago ? `${Math.floor(ago / 60)}분 ${ago % 60}초 전` : "지금"} ${format(point[key])}`;
    } else {
      note.textContent = caption;
    }
  }
  svg.addEventListener("pointermove", (event) => {
    const box = svg.getBoundingClientRect();
    pointer = Math.min(1, Math.max(0, (event.clientX - box.left) / box.width));
    describe();
  });
  svg.addEventListener("pointerleave", () => {
    pointer = null;
    describe();
  });

  return function update(newPoints, newCaption) {
    points = newPoints;
    caption = newCaption;
    const first = SLOTS - points.length;
    const y = (v) => 100 - (Math.min(max, Math.max(min, v)) - min) / (max - min) * 100;
    const path = points.map((p, i) => `${first + i} ${y(p[key]).toFixed(1)}`).join("L");
    line.setAttribute("d", path && `M${path}`);
    area.setAttribute("d", path && `M${first} 100L${path}V100Z`);
    const highest = Math.max(...points.map((p) => p[key]));
    svg.setAttribute("aria-label", points.length ? `최근 10분 최고 ${format(highest)}` : "아직 기록이 없음");
    describe();
  };
}

const trends = {
  cpu: makeTrend("cpu", "cpu", 0, 100, percent),
  memory: makeTrend("memory", "memory", 0, 100, percent),
  temp: makeTrend("temp", "temp", 20, 100, degrees),
};

/* 화면 채우기 */

function value(number, unit) {
  return unit ? [number, " ", el("small", "", unit)] : [number];
}

function setMeter(meter, amount, isError) {
  meter.className = isError ? "meter error" : "meter";
  meter.firstElementChild.style.width = `${Math.min(100, amount)}%`;
}

// /usr/bin/vim notes.md → vim notes.md. 커널 일꾼의 이름([kworker/0:1])은 그대로 둔다.
const shortCommand = (command) => command.replace(/^[^\s[]*\/(?=\S)/, "");

// 표를 채운다. 줄이 없으면 empty를 보여 준다.
function fillTable(id, rows, empty) {
  if (rows.length === 0) {
    const cell = el("td", "empty", empty);
    cell.colSpan = $(id).tHead.rows[0].cells.length;
    rows = [el("tr", "", cell)];
  }
  $(id).tBodies[0].replaceChildren(...rows);
}

// 길어서 잘릴 수 있는 칸. 마우스를 올리면 전체가 보인다.
function longCell(className, text, full = text) {
  const cell = el("td", className, text);
  cell.title = full;
  return cell;
}

function showServer(s) {
  document.title = s.host.name;
  $("host").textContent = s.host.name;
  $("about").textContent = `${s.host.os} · 커널 ${s.host.kernel} · 켜진 지 ${duration(s.host.uptime)}`;

  const { cpu, memory, battery } = s;
  $("cpu").replaceChildren(...value(percent(cpu.usage)));
  trends.cpu(s.history, `부하 ${cpu.load.map((n) => n.toFixed(2)).join(" / ")}`);
  $("cpu-note").title = "1분, 5분, 15분 동안 CPU를 쓰거나 기다린 프로그램의 평균 개수";
  const model = cpu.model.replace(/\((R|TM)\)|Intel|Core|CPU|@.*$/g, "").trim(); // i5-10210U
  $("threads-title").textContent = [`스레드 ${cpu.threads.length}개`, model, cpu.ghz && `${cpu.ghz.toFixed(1)}GHz`].filter(Boolean).join(" · ");
  $("threads").style.setProperty("--rows", Math.ceil(cpu.threads.length / 2));
  $("threads").replaceChildren(...cpu.threads.map((usage, i) => {
    // 네모는 8px마다 하나씩이다. 조금이라도 일하면 하나는 칠한다.
    const bar = el("i");
    bar.style.width = usage < 1 ? 0 : `max(7px, round(${usage}%, 8px) - 1px)`;
    return el("div", "thread", el("span", "", i), el("div", "", bar), el("b", "", percent(usage)));
  }));

  $("memory").replaceChildren(...value(bytes(memory.used), "사용"));
  trends.memory(s.history, [
    `${bytes(memory.total)} 중 ${percent(memory.used / memory.total * 100)}`,
    memory.swapUsed && `스왑 ${bytes(memory.swapUsed)}`,
  ].filter(Boolean).join(" · "));

  const cpuTemp = s.sensors.find((sensor) => sensor.name === "CPU");
  const others = s.sensors.filter((sensor) => sensor !== cpuTemp);
  $("temp").replaceChildren(...value(cpuTemp ? degrees(cpuTemp.temp) : "모름"));
  trends.temp(cpuTemp ? s.history : [], others.map((o) => `${o.name} ${degrees(o.temp)}`).join(" · "));

  // 첫 번째가 기본 디스크다. 더 연결한 디스크는 그 아래에 작게 보여 준다.
  $("disks").replaceChildren(...s.disks.flatMap((disk, i) => {
    const total = disk.used + disk.free;
    const meter = el("div", "", el("i"));
    setMeter(meter, disk.used / total * 100, disk.used / total > 0.9);
    return i === 0
      ? [el("p", "value", ...value(bytes(disk.free), "남음")), meter, el("p", "note", `${bytes(total)} 중 ${bytes(disk.used)} 사용`)]
      : [el("p", "note extra", `${disk.path} · ${bytes(disk.free)} 남음`), meter];
  }));

  if (battery) {
    $("battery").replaceChildren(...value(percent(battery.percent)));
    setMeter($("battery-meter"), battery.percent, !battery.pluggedIn);
    $("battery-note").textContent = [
      battery.pluggedIn ? (battery.status === "Charging" ? "충전 중" : "전원 연결됨") : "전원 빠짐",
      battery.hours && `${duration(battery.hours * 3600)} 남음`,
      battery.health && `수명 ${percent(battery.health)}`,
    ].filter(Boolean).join(" · ");
  } else {
    $("battery").replaceChildren(...value("없음"));
    $("battery-meter").hidden = true;
  }
}

function showNetwork(interfaces) {
  const kinds = { wifi: "와이파이", lan: "랜", virtual: "가상" };
  $("network").replaceChildren(...interfaces.map((i) => {
    const [address, ...rest] = i.ips;
    const box = el("div", "interface", el("h3", "", `${kinds[i.kind]} ${i.name}`));
    if (!address) {
      box.append(el("p", "address off", i.kind === "lan" && !i.up ? "선이 꽂혀 있지 않음" : "연결 안 됨"));
    } else {
      box.append(
        el("p", "address", address),
        el("p", "note", [
          `받기 ${bytes(i.receive)}/s`,
          `보내기 ${bytes(i.send)}/s`,
          i.signal && `신호 ${i.signal}dBm (${i.signal >= -60 ? "좋음" : i.signal >= -70 ? "보통" : "약함"})`,
        ].filter(Boolean).join(" · ")),
        ...rest.map((ip) => el("p", "note", ip)),
      );
    }
    box.append(el("p", "note", [i.gateway && `공유기 ${i.gateway}`, i.mac && `MAC ${i.mac}`].filter(Boolean).join(" · ")));
    return box;
  }));
}

function showSSH(list) {
  $("ssh-count").textContent = list.length || "";
  fillTable("ssh", list.map((c) => {
    const local = c.from === "127.0.0.1" || c.from === "::1";
    const running = c.command && !c.waiting;
    const idle = c.waiting ? "명령 기다리는 중" : "화면 없는 연결 (포트 연결 등)";
    return el("tr", "",
      longCell("mono", local ? `${c.from} (터널)` : c.from),
      running ? longCell("mono", shortCommand(c.command), c.command) : longCell("", idle),
      longCell("wide", [c.user, c.tty].filter(Boolean).join(" · ")),
      el("td", "number", c.seconds ? duration(c.seconds) : ""),
    );
  }), "지금 접속한 기기가 없어요.");
}

function showTmux(sessions, now) {
  $("tmux-count").textContent = sessions.length || "";
  const home = (path) => path.replace(/^\/home\/[^/]+/, "~");
  fillTable("tmux", sessions.flatMap((session) => session.panes.map((pane, i) => {
    const quiet = now - pane.active; // tmux는 창마다 하나씩만 알려 준다. 같은 창의 둘째 칸부터는 비운다
    const sameWindow = i > 0 && session.panes[i - 1].window === pane.window;
    return el("tr", "",
      i ? el("td") : longCell("", session.attached ? `${session.name} (보는 중)` : session.name, session.name),
      sameWindow ? el("td", "wide") : longCell("wide", pane.window.replace(":", " ")),
      longCell("", pane.title ? `${pane.command} · ${pane.title}` : pane.command),
      longCell("wide mono", home(pane.path), pane.path),
      el("td", "number", sameWindow ? "" : quiet < 10 ? "방금" : `${duration(quiet)} 전`),
    );
  })), "켜져 있는 tmux가 없어요.");
}

let sortBy = "cpu";
let processes = { total: 0, list: [] };

function showProcesses() {
  $("process-count").textContent = processes.total;
  const top = processes.list.toSorted((a, b) => b[sortBy] - a[sortBy] || b.memory - a.memory).slice(0, 15);
  fillTable("processes", top.map((p) => el("tr", "",
    longCell("mono", shortCommand(p.command), p.command),
    el("td", "number", `${p.cpu.toFixed(1)}%`),
    el("td", "number", bytes(p.memory)),
    el("td", "number wide", duration(p.seconds)),
    longCell("wide", p.user),
    el("td", "number wide", p.pid),
  )), "");
}

for (const button of document.querySelectorAll("[data-sort]")) {
  button.addEventListener("click", () => {
    sortBy = button.dataset.sort;
    for (const b of document.querySelectorAll("[data-sort]")) b.setAttribute("aria-pressed", b === button);
    showProcesses();
  });
}

/* 맨 위의 상태: 온라인, 오류, 오프라인 */

function showState(className, name, detail = "") {
  if ($("state").textContent === name + detail) return; // 같은 말을 화면 읽기 프로그램이 계속 읽지 않게 한다
  $("state").replaceChildren(el("b", className, name));
  if (detail) $("state").append(el("span", "note", detail));
}

/* 물어보기 */

let lastTime = "";

async function refresh() {
  let response, text;
  try {
    response = await fetch("api/status", { signal: AbortSignal.timeout(5000) });
    text = await response.text();
  } catch {
    // 답이 없다. 홈서버가 꺼졌는지, 대시보드나 SSH만 멈췄는지는 여기서 알 수 없다.
    showState("offline", "오프라인", `홈서버나 대시보드가 꺼졌거나 SSH 연결이 끊겼어요${lastTime && ` · ${lastTime}까지의 상태`}`);
    $("main").classList.add("stale");
    return;
  }
  $("main").classList.remove("stale");
  try {
    if (!response.ok) throw new Error(`${response.status} ${response.statusText}`);
    const s = JSON.parse(text);
    showServer(s);
    showNetwork(s.network);
    showSSH(s.ssh);
    showTmux(s.tmux, Date.parse(s.time) / 1000);
    processes = s.processes;
    showProcesses();
    lastTime = new Date(s.time).toLocaleTimeString("ko-KR");
    if (s.problems.length) showState("error", "오류", s.problems.map((p) => p.text).join(" · "));
    else showState("", "온라인");
  } catch (error) { // 답은 왔는데 읽거나 그리다가 실패했다. 대시보드의 버그다
    console.error(error);
    showState("error", "오류", `대시보드에 문제가 생겼어요 (${error.message})`);
  }
}

// 다른 탭을 보는 동안에는 쉰다.
async function loop() {
  if (!document.hidden) await refresh();
  setTimeout(loop, 2000);
}
document.addEventListener("visibilitychange", () => document.hidden || refresh());
loop();
