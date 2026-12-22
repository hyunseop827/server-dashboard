// Asks the home server for its state every 2 seconds and fills in the blanks on the page.

const $ = (id) => document.getElementById(id);

// el("td", "mono", "vim") makes <td class="mono">vim</td>.
// Text given to append always stays text. HTML hidden in a command or a tmux title does not run.
function el(tag, className, ...children) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  node.append(...children);
  return node;
}

/* Numbers that are easy to read */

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
  if (days) return `${days}d ${hours % 24}h`;
  if (hours) return `${hours}h ${minutes % 60}m`;
  if (minutes) return `${minutes}m`;
  return `${Math.floor(seconds)}s`;
}

const percent = (n) => `${Math.round(n)}%`;
const degrees = (n) => `${Math.round(n)}°C`;

/* Graphs of the last 10 minutes. The newest value is on the right. */

const SLOTS = 300; // how many the server keeps (historySize in status.go)
const GAP = 2; // seconds between two points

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
  let pointer = null; // where the mouse is. 0 is the left edge, 1 is the right edge

  // When the mouse is on the graph, show the value at that time instead of the caption.
  function describe() {
    const first = SLOTS - points.length;
    const slot = pointer === null ? -1 : Math.round(pointer * (SLOTS - 1));
    const point = points[slot - first];
    cursor.setAttribute("d", point ? `M${slot} 0V100` : "");
    if (point) {
      const ago = (SLOTS - 1 - slot) * GAP;
      note.textContent = `${format(point[key])} · ${ago ? `${Math.floor(ago / 60)}m ${ago % 60}s ago` : "now"}`;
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
    svg.setAttribute("aria-label", points.length ? `Highest in the last 10 minutes: ${format(highest)}` : "No data yet");
    describe();
  };
}

const trends = {
  cpu: makeTrend("cpu", "cpu", 0, 100, percent),
  memory: makeTrend("memory", "memory", 0, 100, percent),
  temp: makeTrend("temp", "temp", 20, 100, degrees),
};

/* Fill in the page */

function value(number, unit) {
  return unit ? [number, " ", el("small", "", unit)] : [number];
}

function setMeter(meter, amount, isError) {
  meter.className = isError ? "meter error" : "meter";
  meter.firstElementChild.style.width = `${Math.min(100, amount)}%`;
}

// /usr/bin/vim notes.md → vim notes.md. Names of kernel workers ([kworker/0:1]) stay as they are.
const shortCommand = (command) => command.replace(/^[^\s[]*\/(?=\S)/, "");

// Fills a table. Without rows it shows the text in empty.
function fillTable(id, rows, empty) {
  if (rows.length === 0) {
    const cell = el("td", "empty", empty);
    cell.colSpan = $(id).tHead.rows[0].cells.length;
    rows = [el("tr", "", cell)];
  }
  $(id).tBodies[0].replaceChildren(...rows);
}

// A cell that may be cut off. With the mouse on it, all of it is shown.
function longCell(className, text, full = text) {
  const cell = el("td", className, text);
  cell.title = full;
  return cell;
}

function showServer(s) {
  document.title = s.host.name;
  $("host").textContent = s.host.name;
  $("about").textContent = `${s.host.os} · kernel ${s.host.kernel} · up ${duration(s.host.uptime)}`;

  const { cpu, memory, battery } = s;
  $("cpu").replaceChildren(...value(percent(cpu.usage)));
  trends.cpu(s.history, `Load ${cpu.load.map((n) => n.toFixed(2)).join(" / ")}`);
  $("cpu-note").title = "Average number of programs using or waiting for the CPU in 1, 5 and 15 minutes";
  const model = cpu.model.replace(/\((R|TM)\)|Intel|Core|CPU|@.*$/g, "").trim(); // i5-10210U
  $("threads-title").textContent = [`${cpu.threads.length} threads`, model, cpu.ghz && `${cpu.ghz.toFixed(1)}GHz`].filter(Boolean).join(" · ");
  $("threads").style.setProperty("--rows", Math.ceil(cpu.threads.length / 2));
  $("threads").replaceChildren(...cpu.threads.map((usage, i) => {
    // There is a block every 8px. Color at least one if the thread does anything at all.
    const bar = el("i");
    bar.style.width = usage < 1 ? 0 : `max(7px, round(${usage}%, 8px) - 1px)`;
    return el("div", "thread", el("span", "", i), el("div", "", bar), el("b", "", percent(usage)));
  }));

  $("memory").replaceChildren(...value(bytes(memory.used), "used"));
  trends.memory(s.history, [
    `${percent(memory.used / memory.total * 100)} of ${bytes(memory.total)}`,
    memory.swapUsed && `swap ${bytes(memory.swapUsed)}`,
  ].filter(Boolean).join(" · "));

  const cpuTemp = s.sensors.find((sensor) => sensor.name === "CPU");
  const others = s.sensors.filter((sensor) => sensor !== cpuTemp);
  $("temp").replaceChildren(...value(cpuTemp ? degrees(cpuTemp.temp) : "Unknown"));
  trends.temp(cpuTemp ? s.history : [], others.map((o) => `${o.name} ${degrees(o.temp)}`).join(" · "));

  // The first one is the main disk. Disks that were added later are shown smaller below it.
  $("disks").replaceChildren(...s.disks.flatMap((disk, i) => {
    const total = disk.used + disk.free;
    const meter = el("div", "", el("i"));
    setMeter(meter, disk.used / total * 100, disk.used / total > 0.9);
    return i === 0
      ? [el("p", "value", ...value(bytes(disk.free), "free")), meter, el("p", "note", `${bytes(disk.used)} of ${bytes(total)} used`)]
      : [el("p", "note extra", `${disk.path} · ${bytes(disk.free)} free`), meter];
  }));

  if (battery) {
    $("battery").replaceChildren(...value(percent(battery.percent)));
    setMeter($("battery-meter"), battery.percent, !battery.pluggedIn);
    $("battery-note").textContent = [
      battery.pluggedIn ? (battery.status === "Charging" ? "Charging" : "Plugged in") : "Unplugged",
      battery.hours && `${duration(battery.hours * 3600)} left`,
      battery.health && `health ${percent(battery.health)}`,
    ].filter(Boolean).join(" · ");
  } else {
    $("battery").replaceChildren(...value("None"));
    $("battery-meter").hidden = true;
  }
}

function showNetwork(interfaces) {
  const kinds = { wifi: "Wi-Fi", lan: "LAN", virtual: "Virtual" };
  $("network").replaceChildren(...interfaces.map((i) => {
    const [address, ...rest] = i.ips;
    const box = el("div", "interface", el("h3", "", `${kinds[i.kind]} ${i.name}`));
    if (!address) {
      box.append(el("p", "address off", i.kind === "lan" && !i.up ? "No cable" : "Not connected"));
    } else {
      box.append(
        el("p", "address", address),
        el("p", "note", [
          `Down ${bytes(i.receive)}/s`,
          `up ${bytes(i.send)}/s`,
          i.signal && `signal ${i.signal}dBm (${i.signal >= -60 ? "good" : i.signal >= -70 ? "fair" : "weak"})`,
        ].filter(Boolean).join(" · ")),
        ...rest.map((ip) => el("p", "note", ip)),
      );
    }
    box.append(el("p", "note", [i.gateway && `Router ${i.gateway}`, i.mac && `MAC ${i.mac}`].filter(Boolean).join(" · ")));
    return box;
  }));
}

function showSSH(list) {
  $("ssh-count").textContent = list.length || "";
  fillTable("ssh", list.map((c) => {
    const local = c.from === "127.0.0.1" || c.from === "::1";
    const running = c.command && !c.waiting;
    const idle = c.waiting ? "Waiting for a command" : "No screen (port forwarding)";
    return el("tr", "",
      longCell("mono", local ? `${c.from} (tunnel)` : c.from),
      running ? longCell("mono", shortCommand(c.command), c.command) : longCell("", idle),
      longCell("wide", [c.user, c.tty].filter(Boolean).join(" · ")),
      el("td", "number", c.seconds ? duration(c.seconds) : ""),
    );
  }), "Nobody is connected.");
}

function showTmux(sessions, now) {
  $("tmux-count").textContent = sessions.length || "";
  const home = (path) => path.replace(/^\/home\/[^/]+/, "~");
  fillTable("tmux", sessions.flatMap((session) => session.panes.map((pane, i) => {
    const quiet = now - pane.active; // tmux only tells this for a whole window, so leave it out for its other parts
    const sameWindow = i > 0 && session.panes[i - 1].window === pane.window;
    return el("tr", "",
      i ? el("td") : longCell("", session.attached ? `${session.name} (attached)` : session.name, session.name),
      sameWindow ? el("td", "wide") : longCell("wide", pane.window.replace(":", " ")),
      longCell("", pane.title ? `${pane.command} · ${pane.title}` : pane.command),
      longCell("wide mono", home(pane.path), pane.path),
      el("td", "number", sameWindow ? "" : quiet < 10 ? "just now" : `${duration(quiet)} ago`),
    );
  })), "No tmux session is open.");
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

/* State at the top: online, error, offline */

function showState(className, name, detail = "") {
  if ($("state").textContent === name + detail) return; // so that screen readers do not repeat the same words
  $("state").replaceChildren(el("b", className, name));
  if (detail) $("state").append(el("span", "note", detail));
}

/* Ask the server */

let lastTime = "";

async function refresh() {
  let response, text;
  try {
    response = await fetch("api/status", { signal: AbortSignal.timeout(5000) });
    text = await response.text();
  } catch {
    // No answer. The page cannot tell if the server is off or if only the dashboard or SSH stopped.
    showState("offline", "Offline", `The server or the dashboard is off, or SSH is disconnected${lastTime && ` · last state from ${lastTime}`}`);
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
    lastTime = new Date(s.time).toLocaleTimeString("en-GB");
    if (s.problems.length) showState("error", "Error", s.problems.join(" · "));
    else showState("", "Online");
  } catch (error) { // there was an answer, but reading or drawing it failed. That is a bug in the dashboard
    console.error(error);
    showState("error", "Error", `The dashboard has a problem (${error.message})`);
  }
}

// Rest while another tab is open.
async function loop() {
  if (!document.hidden) await refresh();
  setTimeout(loop, 2000);
}
document.addEventListener("visibilitychange", () => document.hidden || refresh());
loop();
