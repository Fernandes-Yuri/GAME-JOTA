/**
 * GAME-JOTA PWA — testes de perfis e touchpad SEM browser.
 *
 * Roda o controller.js REAL (vm) com stubs de DOM/localStorage/WebSocket e
 * prova, evento por evento, o JSON exato que vai no WebSocket, além de:
 *  - troca de perfil com 1 toque (ciclo + pílula) persistida em localStorage;
 *  - troca sem reload / sem derrubar o WebSocket;
 *  - liberação de teclas presas ao trocar de perfil;
 *  - touchpad relativo coalescido (mouse_move), clamp ±200, tap/2 dedos;
 *  - posse dos recursos antigos (token, gate de orientação, botões, etc.).
 *
 * Rodar: node --test pwa-controller/tests
 */

import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const CONTROLLER_SOURCE = fs.readFileSync(path.join(here, "..", "controller.js"), "utf8");

// Allowlist acordada no contrato (orchestrator/input_bridge.py ALLOWED_KEYS).
// Nomes no formato do xdotool: setas são Up/Down/Left/Right.
const ALLOWED_KEYS = new Set([
  "a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m",
  "n", "o", "p", "q", "r", "s", "t", "u", "v", "w", "x", "y", "z",
  "0", "1", "2", "3", "4", "5", "6", "7", "8", "9",
  "space", "Return", "Escape", "Tab", "BackSpace",
  "Up", "Down", "Left", "Right",
  "Shift_L", "Shift_R", "Control_L", "Alt_L",
]);

const ELEMENT_IDS = [
  "appRoot", "connDot", "connText", "rttText", "sessionInfo", "openQrBtn",
  "rotateBtn", "rotateGate", "forceRotateBtn", "modeToggle", "installBtn",
  "installGuide", "pairModal", "pairHint", "scanQrBtn", "qrVideo", "qrCanvas",
  "manualTokenForm", "manualTokenInput", "gamepadView", "mouseView",
  "openGameBtn", "hubBtn", "stopBtn", "profileCycleBtn", "diamondCluster", "consoleCluster",
  "cameraPad", "cameraHint", "stickHint", "stickBase", "stickKnob", "touchPad",
  "textForm", "textInput", "leftClick", "rightClick",
  "actTop", "actLeft", "actRight", "actBottom", "actCenter",
  "consoleTriangle", "consoleSquare", "consoleCircle", "consoleCross",
  "consoleL1", "consoleR1", "consoleSelect", "consoleStart",
  "mouseEnter", "mouseBack",
];

const PROFILE_PILL_IDS = ["poki", "wasd", "console"];

// ---------------------------------------------------------------------------
// Stubs de DOM
// ---------------------------------------------------------------------------
function makeElement(id) {
  const el = {
    id: id || "",
    attrs: Object.create(null),
    classes: new Set(),
    style: {},
    innerHTML: "",
    textContent: "",
    value: "",
    listeners: Object.create(null),
    rect: { left: 0, top: 0, width: 0, height: 0 },
    addEventListener(type, fn) {
      if (!this.listeners[type]) this.listeners[type] = [];
      this.listeners[type].push(fn);
    },
    removeEventListener(type, fn) {
      const list = this.listeners[type];
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    },
    getAttribute(name) {
      return Object.prototype.hasOwnProperty.call(this.attrs, name) ? this.attrs[name] : null;
    },
    setAttribute(name, value) {
      this.attrs[name] = String(value);
    },
    removeAttribute(name) {
      delete this.attrs[name];
    },
    getBoundingClientRect() {
      return this.rect;
    },
    querySelector() {
      return null;
    },
  };
  el.classList = {
    add(...names) { names.forEach((n) => el.classes.add(n)); },
    remove(...names) { names.forEach((n) => el.classes.delete(n)); },
    toggle(name, force) {
      if (force === undefined) {
        if (el.classes.has(name)) el.classes.delete(name);
        else el.classes.add(name);
      } else if (force) {
        el.classes.add(name);
      } else {
        el.classes.delete(name);
      }
      return el.classes.has(name);
    },
    contains(name) { return el.classes.has(name); },
  };
  return el;
}

/**
 * Dispara um evento de toque em um elemento stub.
 * points = changedTouches; allPoints = touches (dedos ativos restantes).
 */
function fireTouch(el, type, points, allPoints) {
  const toTouch = (p) => ({
    identifier: p.id === undefined ? 0 : p.id,
    clientX: p.x === undefined ? 0 : p.x,
    clientY: p.y === undefined ? 0 : p.y,
  });
  const changedTouches = (points || []).map(toTouch);
  const touches = (allPoints || points || []).map(toTouch);
  const evt = {
    type,
    changedTouches,
    touches,
    defaultPrevented: false,
    preventDefault() { evt.defaultPrevented = true; },
    stopPropagation() {},
  };
  const handlers = el.listeners[type] || [];
  for (const fn of handlers) fn(evt);
  return evt;
}

function fireClick(el) {
  const evt = {
    type: "click",
    defaultPrevented: false,
    preventDefault() { evt.defaultPrevented = true; },
    stopPropagation() {},
  };
  const handlers = el.listeners.click || [];
  for (const fn of handlers) fn(evt);
  return evt;
}

// ---------------------------------------------------------------------------
// Boot do controller com stubs (um ambiente isolado por teste)
// ---------------------------------------------------------------------------
function boot(options = {}) {
  const storage = options.storage || new Map();
  if (options.token !== false && options.search === undefined) {
    if (!storage.has("game_jota_active_token")) {
      storage.set("game_jota_active_token", options.token || "token-teste");
    }
  }

  const elements = Object.create(null);
  const documentListeners = Object.create(null);
  const openedWindows = [];

  function ensureElement(id) {
    if (!elements[id]) elements[id] = makeElement(id);
    return elements[id];
  }

  // Elementos usados pelo controller (mesmos ids do index.html)
  ELEMENT_IDS.forEach((id) => ensureElement(id));
  // Classes iniciais do index.html (o controller conta com elas até interagir)
  ["mouseView", "openGameBtn", "installGuide", "pairModal", "rotateGate",
    "qrVideo", "qrCanvas", "consoleCluster"].forEach((id) => {
    ensureElement(id).classList.add("hidden");
  });
  ensureElement("stickBase").rect = { left: 0, top: 0, width: 156, height: 156 };
  ensureElement("cameraPad").rect = { left: 300, top: 0, width: 200, height: 200 };
  ensureElement("touchPad").rect = { left: 0, top: 0, width: 400, height: 200 };
  ensureElement("mouseEnter").setAttribute("data-key", "Return");
  ensureElement("mouseBack").setAttribute("data-key", "BackSpace");
  PROFILE_PILL_IDS.forEach((id) => {
    const pill = ensureElement("profilePill_" + id);
    pill.setAttribute("data-profile-id", id);
  });

  const document = {
    getElementById(id) { return ensureElement(id); },
    querySelectorAll(selector) {
      if (selector === "[data-key]") {
        return Object.values(elements).filter((el) => el.getAttribute("data-key"));
      }
      if (selector === "[data-profile-id]") {
        return Object.values(elements).filter((el) => el.getAttribute("data-profile-id"));
      }
      return [];
    },
    addEventListener(type, fn) {
      if (!documentListeners[type]) documentListeners[type] = [];
      documentListeners[type].push(fn);
    },
    removeEventListener() {},
  };

  const localStorage = {
    getItem(key) { return storage.has(key) ? storage.get(key) : null; },
    setItem(key, value) { storage.set(key, String(value)); },
    removeItem(key) { storage.delete(key); },
  };

  // WebSocket fake: registra exatamente o JSON enviado
  const wsInstances = [];
  function FakeWebSocket(url) {
    this.url = url;
    this.readyState = 0;
    this.sent = [];
    this.closed = false;
    this.closeCode = null;
    wsInstances.push(this);
  }
  FakeWebSocket.prototype.send = function (data) {
    if (this.readyState !== 1) throw new Error("send() antes do onopen: " + data);
    this.sent.push(JSON.parse(data));
  };
  FakeWebSocket.prototype.close = function (code) {
    this.closed = true;
    this.readyState = 3;
    this.closeCode = code === undefined ? 1000 : code;
    if (this.onclose) this.onclose({ code: this.closeCode });
  };
  FakeWebSocket.prototype.open = function () {
    this.readyState = 1;
    if (this.onopen) this.onopen({});
  };

  const timers = [];
  let timerSeq = 0;
  function fakeSetTimeout(fn, ms) {
    timerSeq += 1;
    timers.push({ id: timerSeq, fn, ms: ms || 0 });
    return timerSeq;
  }
  function fakeClearTimeout(id) {
    const idx = timers.findIndex((t) => t.id === id);
    if (idx >= 0) timers.splice(idx, 1);
  }
  function flushTimers() {
    const pending = timers.splice(0);
    pending.forEach((t) => t.fn());
  }

  const rafQueue = [];
  function fakeRaf(cb) {
    rafQueue.push(cb);
    return rafQueue.length;
  }
  function flushRaf() {
    let guard = 0;
    while (rafQueue.length && guard < 100) {
      guard += 1;
      const jobs = rafQueue.splice(0);
      jobs.forEach((job) => job());
    }
  }

  const sandbox = {
    console,
    document,
    localStorage,
    navigator: { standalone: false, mediaDevices: null, userAgent: "node-test" },
    location: {
      protocol: "https:",
      host: "127.0.0.1:8787",
      href: "https://127.0.0.1:8787/controller",
      search: options.search || "",
    },
    innerWidth: options.innerWidth || 667,
    innerHeight: options.innerHeight || 375,
    matchMedia() { return { matches: false }; },
    addEventListener() {},
    removeEventListener() {},
    history: { replaceState() {} },
    open(url, target) { openedWindows.push({ url, target }); },
    WebSocket: FakeWebSocket,
    setTimeout: fakeSetTimeout,
    clearTimeout: fakeClearTimeout,
    setInterval() { return 0; },
    clearInterval() {},
    requestAnimationFrame: fakeRaf,
    cancelAnimationFrame() {},
  };
  sandbox.window = sandbox;
  sandbox.self = sandbox;

  vm.createContext(sandbox);
  vm.runInContext(CONTROLLER_SOURCE, sandbox, { filename: "controller.js" });

  const ws = wsInstances[0] || null;
  if (ws) {
    if (options.autoOpen !== false) {
      ws.open();
    }
    ws.sent.length = 0; // nada deve ser enviado no boot
  }

  return {
    sandbox,
    elements,
    storage,
    documentListeners,
    openedWindows,
    wsInstances,
    ws,
    flushRaf,
    flushTimers,
    fireTouch,
    fireClick,
    gameJota() { return sandbox.GameJota; },
    sent() { return ws ? ws.sent : []; },
    clearSent() { if (ws) ws.sent.length = 0; },
  };
}

// ---------------------------------------------------------------------------
// Atalhos de interação (coordenadas do stick stub: 156x156, centro 78,78)
// ---------------------------------------------------------------------------
const STICK_CENTER = 78;

function stickHold(env, dx, dy, id = 11) {
  env.fireTouch(env.elements.stickBase, "touchstart", [{ id, x: STICK_CENTER + dx, y: STICK_CENTER + dy }]);
}
function stickMoveTo(env, dx, dy, id = 11) {
  env.fireTouch(env.elements.stickBase, "touchmove", [{ id, x: STICK_CENTER + dx, y: STICK_CENTER + dy }]);
}
function stickRelease(env, id = 11) {
  env.fireTouch(env.elements.stickBase, "touchend", [{ id, x: STICK_CENTER, y: STICK_CENTER }]);
}

function pressButton(env, elementId, id = 21) {
  env.fireTouch(env.elements[elementId], "touchstart", [{ id, x: 10, y: 10 }]);
}
function releaseButton(env, elementId, id = 21) {
  env.fireTouch(env.elements[elementId], "touchend", [{ id, x: 10, y: 10 }]);
}
function tapButton(env, elementId) {
  pressButton(env, elementId);
  releaseButton(env, elementId);
}

function dragPad(env, elementId, from, to, id = 9) {
  env.fireTouch(env.elements[elementId], "touchstart", [{ id, x: from.x, y: from.y }]);
  env.fireTouch(env.elements[elementId], "touchmove", [{ id, x: to.x, y: to.y }]);
  env.flushRaf();
  env.fireTouch(env.elements[elementId], "touchend", [{ id, x: to.x, y: to.y }]);
}

function keyEvent(key, pressed) {
  return { type: "key", key, pressed };
}
function moveEvent(dx, dy) {
  return { type: "mouse_move", dx, dy };
}
function btnEvent(button, pressed) {
  return { type: "mouse_btn", button, pressed };
}

// ===========================================================================
// 1. Definição dos perfis (contrato)
// ===========================================================================
test("perfis: ids esperados e TODAS as teclas dentro da allowlist do contrato", () => {
  const env = boot();
  const jota = env.gameJota();
  assert.ok(jota, "window.GameJota deve existir (API de observabilidade)");
  assert.deepStrictEqual(
    [...jota.profiles].map((p) => p.id),
    ["poki", "wasd", "console"]
  );

  for (const profile of jota.profiles) {
    assert.ok(profile.stick && profile.buttons, profile.id + " sem mapa");
    for (const axis of ["up", "down", "left", "right"]) {
      assert.ok(
        ALLOWED_KEYS.has(profile.stick[axis]),
        `${profile.id}.stick.${axis} = ${profile.stick[axis]} fora da allowlist`
      );
    }
    for (const slot of Object.keys(profile.buttons)) {
      const cfg = profile.buttons[slot];
      if (!cfg) continue;
      assert.ok(
        ALLOWED_KEYS.has(cfg.key),
        `${profile.id}.buttons.${slot} = ${cfg.key} fora da allowlist`
      );
    }
  }

  // Contrato explícito do Bloco 2
  const byId = Object.fromEntries([...jota.profiles].map((p) => [p.id, p]));
  assert.deepStrictEqual(Object.assign({}, byId.poki.stick), { up: "Up", down: "Down", left: "Left", right: "Right" });
  assert.deepStrictEqual(byId.poki.buttons.top.key, "Escape");
  assert.deepStrictEqual(byId.poki.buttons.center.key, "Return");
  assert.deepStrictEqual(byId.poki.buttons.bottom.key, "space");
  assert.strictEqual(byId.poki.buttons.left.key, "z");
  assert.strictEqual(byId.poki.buttons.right.key, "x");

  assert.deepStrictEqual(Object.assign({}, byId.wasd.stick), { up: "w", down: "s", left: "a", right: "d" });
  assert.strictEqual(byId.wasd.buttons.top.key, "Escape");
  assert.strictEqual(byId.wasd.buttons.left.key, "Shift_L");
  assert.strictEqual(byId.wasd.buttons.right.key, "e");
  assert.strictEqual(byId.wasd.buttons.bottom.key, "space");
  assert.strictEqual(byId.wasd.buttons.center, null);

  assert.deepStrictEqual(Object.assign({}, byId.console.stick), { up: "Up", down: "Down", left: "Left", right: "Right" });
  assert.strictEqual(byId.console.buttons.cross.key, "z");
  assert.strictEqual(byId.console.buttons.circle.key, "x");
  assert.strictEqual(byId.console.buttons.square.key, "a");
  assert.strictEqual(byId.console.buttons.triangle.key, "s");
  assert.strictEqual(byId.console.buttons.l1.key, "q");
  assert.strictEqual(byId.console.buttons.r1.key, "e");
  assert.strictEqual(byId.console.buttons.start.key, "Return");
  assert.strictEqual(byId.console.buttons.select.key, "Shift_R");
});

// ===========================================================================
// 2. Perfil Poki / Setas
// ===========================================================================
test("poki: é o perfil padrão, mostra no HUD e setas batem exatamente", () => {
  const env = boot();
  const jota = env.gameJota();
  assert.strictEqual(jota.getProfileId(), "poki");
  assert.match(env.elements.profileCycleBtn.textContent, /Poki/);
  assert.ok(env.elements.profilePill_poki.classList.contains("active"));

  const cases = [
    { dx: 0, dy: -52, key: "Up" },
    { dx: 0, dy: 52, key: "Down" },
    { dx: -52, dy: 0, key: "Left" },
    { dx: 52, dy: 0, key: "Right" },
  ];
  for (const c of cases) {
    env.clearSent();
    stickHold(env, c.dx, c.dy);
    assert.deepStrictEqual(env.sent(), [keyEvent(c.key, true)], "press " + c.key);
    stickRelease(env);
    assert.deepStrictEqual(
      env.sent(),
      [keyEvent(c.key, true), keyEvent(c.key, false)],
      "release " + c.key
    );
  }

  // Diagonal: dois eixos ao mesmo tempo (ordem up/down/left/right)
  env.clearSent();
  stickHold(env, 52, -52);
  assert.deepStrictEqual(env.sent(), [keyEvent("Up", true), keyEvent("Right", true)]);
  stickRelease(env);
});

test("poki: botões -> Escape, z, x, space, Return (eventos exatos)", () => {
  const env = boot();
  const expected = [
    ["actTop", "Escape"],
    ["actLeft", "z"],
    ["actRight", "x"],
    ["actBottom", "space"],
    ["actCenter", "Return"],
  ];
  for (const [elementId, key] of expected) {
    env.clearSent();
    tapButton(env, elementId);
    assert.deepStrictEqual(
      env.sent(),
      [keyEvent(key, true), keyEvent(key, false)],
      "botão " + elementId + " deve mandar " + key
    );
  }
  // Botão central visível no Poki
  assert.ok(!env.elements.actCenter.classList.contains("hidden"));
});

// ===========================================================================
// 3. Perfil 3D / WASD
// ===========================================================================
test("wasd: troca de perfil muda analógico para w/a/s/d e botões para space/Shift_L/e", () => {
  const env = boot();
  assert.strictEqual(env.gameJota().setProfile("wasd"), true);
  assert.strictEqual(env.gameJota().getProfileId(), "wasd");

  const cases = [
    { dx: 0, dy: -52, key: "w" },
    { dx: 0, dy: 52, key: "s" },
    { dx: -52, dy: 0, key: "a" },
    { dx: 52, dy: 0, key: "d" },
  ];
  for (const c of cases) {
    env.clearSent();
    stickHold(env, c.dx, c.dy);
    assert.deepStrictEqual(env.sent(), [keyEvent(c.key, true)], "press " + c.key);
    stickRelease(env);
    assert.deepStrictEqual(env.sent(), [keyEvent(c.key, true), keyEvent(c.key, false)]);
  }

  const buttons = [
    ["actTop", "Escape"],
    ["actLeft", "Shift_L"],
    ["actRight", "e"],
    ["actBottom", "space"],
  ];
  for (const [elementId, key] of buttons) {
    env.clearSent();
    tapButton(env, elementId);
    assert.deepStrictEqual(env.sent(), [keyEvent(key, true), keyEvent(key, false)]);
  }

  // Centro não existe no 3D: escondido, sem data-key e sem evento
  assert.ok(env.elements.actCenter.classList.contains("hidden"));
  assert.strictEqual(env.elements.actCenter.getAttribute("data-key"), null);
  env.clearSent();
  tapButton(env, "actCenter");
  assert.deepStrictEqual(env.sent(), []);
});

// ===========================================================================
// 4. Perfil Console / PlayStation
// ===========================================================================
test("console: layout completo PlayStation, ombros, Start/Select e mapeamento exato", () => {
  const env = boot();
  env.gameJota().setProfile("console");
  assert.strictEqual(env.gameJota().getProfileId(), "console");

  // Layout: cluster retrô visível, diamante e camera pad escondidos
  assert.ok(!env.elements.consoleCluster.classList.contains("hidden"));
  assert.ok(env.elements.diamondCluster.classList.contains("hidden"));
  assert.ok(env.elements.cameraPad.classList.contains("hidden"));

  // Analógico continua sendo D-pad (setas xdotool)
  env.clearSent();
  stickHold(env, 0, -52);
  assert.deepStrictEqual(env.sent(), [keyEvent("Up", true)]);
  stickRelease(env);

  const buttons = [
    ["consoleCross", "z"],
    ["consoleCircle", "x"],
    ["consoleSquare", "a"],
    ["consoleTriangle", "s"],
    ["consoleL1", "q"],
    ["consoleR1", "e"],
    ["consoleStart", "Return"],
    ["consoleSelect", "Shift_R"],
  ];
  for (const [elementId, key] of buttons) {
    env.clearSent();
    tapButton(env, elementId);
    assert.deepStrictEqual(
      env.sent(),
      [keyEvent(key, true), keyEvent(key, false)],
      "botão console " + elementId
    );
  }
});

// ===========================================================================
// 5. Troca de perfil: 1 toque, persistência, sem reload/reconnect
// ===========================================================================
test("troca de perfil: ciclo de 1 toque + pílula + persistência localStorage", () => {
  const env = boot();
  const jota = env.gameJota();
  assert.strictEqual(jota.getProfileId(), "poki");
  assert.strictEqual(env.storage.get("game_jota_profile"), undefined);

  // Botão de ciclo: Poki -> 3D -> Console -> Poki
  env.fireClick(env.elements.profileCycleBtn);
  assert.strictEqual(jota.getProfileId(), "wasd");
  assert.strictEqual(env.storage.get("game_jota_profile"), "wasd");
  assert.match(env.elements.profileCycleBtn.textContent, /3D/);
  assert.ok(env.elements.profilePill_wasd.classList.contains("active"));
  assert.ok(!env.elements.profilePill_poki.classList.contains("active"));

  env.fireClick(env.elements.profileCycleBtn);
  assert.strictEqual(jota.getProfileId(), "console");
  assert.strictEqual(env.storage.get("game_jota_profile"), "console");

  env.fireClick(env.elements.profileCycleBtn);
  assert.strictEqual(jota.getProfileId(), "poki");
  assert.strictEqual(env.storage.get("game_jota_profile"), "poki");

  // Pílula direta: 1 toque seleciona o perfil
  env.fireClick(env.elements.profilePill_console);
  assert.strictEqual(jota.getProfileId(), "console");
  assert.strictEqual(env.storage.get("game_jota_profile"), "console");

  // Nenhum WebSocket novo / nenhuma queda
  assert.strictEqual(env.wsInstances.length, 1);
  assert.strictEqual(env.ws.closed, false);
  assert.strictEqual(env.ws.readyState, 1);
});

test("troca de perfil solta teclas presas (sem tecla travada no xdotool)", () => {
  const env = boot();
  env.clearSent();
  stickHold(env, 0, -52); // Arrow Up pressionado no Poki
  assert.deepStrictEqual(Array.from(env.gameJota().pressedKeys()), ["Up"]);
  assert.deepStrictEqual(env.sent(), [keyEvent("Up", true)]);

  env.fireClick(env.elements.profilePill_wasd);
  assert.deepStrictEqual(
    env.sent(),
    [keyEvent("Up", true), keyEvent("Up", false)],
    "troca deve soltar a tecla antiga"
  );
  assert.deepStrictEqual(Array.from(env.gameJota().pressedKeys()), []);

  // O dedo continua no analógico; no novo mapa ele manda 's'
  stickMoveTo(env, 0, 52);
  assert.deepStrictEqual(env.sent().slice(2), [keyEvent("s", true)]);
  stickRelease(env);
  assert.strictEqual(env.wsInstances.length, 1);
  assert.strictEqual(env.ws.closed, false);
});

test("boot restaura perfil salvo, aceita ?profile= e ignora valor inválido", () => {
  const storage = new Map([["game_jota_profile", "console"]]);
  const env = boot({ storage });
  assert.strictEqual(env.gameJota().getProfileId(), "console");
  assert.ok(env.elements.profilePill_console.classList.contains("active"));
  assert.ok(env.elements.consoleCluster.classList.contains("hidden") === false);

  const envUrl = boot({ search: "?profile=wasd" });
  assert.strictEqual(envUrl.gameJota().getProfileId(), "wasd");
  assert.strictEqual(envUrl.storage.get("game_jota_profile"), "wasd");

  const envBad = boot({ storage: new Map([["game_jota_profile", "inexistente"]]) });
  assert.strictEqual(envBad.gameJota().getProfileId(), "poki");

  // "Reload": novo controller lendo o mesmo localStorage mantém o perfil
  const storage2 = new Map([["game_jota_active_token", "token-teste"], ["game_jota_profile", "wasd"]]);
  const reloaded = boot({ storage: storage2 });
  assert.strictEqual(reloaded.gameJota().getProfileId(), "wasd");
});

// ===========================================================================
// 6. Touchpad / mouse (navegação no Poki)
// ===========================================================================
test("touchpad: arrasto vira mouse_move relativo coalescido", () => {
  const env = boot();
  env.clearSent();
  // 60 px * sensibilidade 1.4 = 84 px -> uma mensagem
  dragPad(env, "touchPad", { x: 100, y: 100 }, { x: 160, y: 100 });
  assert.deepStrictEqual(env.sent(), [moveEvent(84, 0)]);

  env.clearSent();
  // arrasto na vertical -50 px * 1.4 = -70
  dragPad(env, "touchPad", { x: 100, y: 100 }, { x: 100, y: 50 });
  assert.deepStrictEqual(env.sent(), [moveEvent(0, -70)]);

  // Movimento minúsculo (< 1 px na wire) não vira mouse_move: é tap
  env.clearSent();
  dragPad(env, "touchPad", { x: 100, y: 100 }, { x: 100.2, y: 100 });
  assert.deepStrictEqual(env.sent(), [btnEvent(1, true)]);
  env.flushTimers();
  assert.deepStrictEqual(env.sent(), [btnEvent(1, true), btnEvent(1, false)]);
});

test("touchpad: respeita clamp ±200 por mensagem sem perder movimento", () => {
  const env = boot();
  env.clearSent();
  // 500 px * 1.4 = 700 -> 200+200+200+100
  dragPad(env, "touchPad", { x: 100, y: 100 }, { x: 600, y: 100 });
  const moves = env.sent();
  assert.strictEqual(moves.length, 4);
  let total = 0;
  for (const m of moves) {
    assert.strictEqual(m.type, "mouse_move");
    assert.ok(Math.abs(m.dx) <= 200, "dx acima do clamp: " + m.dx);
    assert.ok(Math.abs(m.dy) <= 200, "dy acima do clamp: " + m.dy);
    total += m.dx;
  }
  assert.strictEqual(total, 700);

  env.clearSent();
  dragPad(env, "touchPad", { x: 100, y: 100 }, { x: 100, y: 700 });
  const vertical = env.sent();
  let totalY = 0;
  for (const m of vertical) {
    assert.ok(Math.abs(m.dy) <= 200);
    totalY += m.dy;
  }
  assert.strictEqual(totalY, 840); // 600 px * 1.4
});

test("touchpad: tap = clique esquerdo, 2 dedos = clique direito, botões dedicados", () => {
  const env = boot();

  // Tap de 1 dedo -> botão 1
  env.clearSent();
  env.fireTouch(env.elements.touchPad, "touchstart", [{ id: 31, x: 50, y: 50 }]);
  env.fireTouch(env.elements.touchPad, "touchend", [{ id: 31, x: 50, y: 50 }]);
  assert.deepStrictEqual(env.sent(), [btnEvent(1, true)]);
  env.flushTimers();
  assert.deepStrictEqual(env.sent(), [btnEvent(1, true), btnEvent(1, false)]);

  // Tap de 2 dedos -> botão 3 (clique direito)
  env.clearSent();
  env.fireTouch(env.elements.touchPad, "touchstart", [{ id: 41, x: 50, y: 50 }], [{ id: 41, x: 50, y: 50 }]);
  env.fireTouch(
    env.elements.touchPad,
    "touchstart",
    [{ id: 42, x: 80, y: 50 }],
    [{ id: 41, x: 50, y: 50 }, { id: 42, x: 80, y: 50 }]
  );
  env.fireTouch(env.elements.touchPad, "touchend", [{ id: 41, x: 50, y: 50 }], [{ id: 42, x: 80, y: 50 }]);
  assert.deepStrictEqual(env.sent(), [btnEvent(3, true)]);
  env.flushTimers();
  assert.deepStrictEqual(env.sent(), [btnEvent(3, true), btnEvent(3, false)]);

  // Botões dedicados
  env.clearSent();
  pressButton(env, "leftClick");
  assert.deepStrictEqual(env.sent(), [btnEvent(1, true)]);
  releaseButton(env, "leftClick");
  assert.deepStrictEqual(env.sent(), [btnEvent(1, true), btnEvent(1, false)]);

  env.clearSent();
  tapButton(env, "rightClick");
  assert.deepStrictEqual(env.sent(), [btnEvent(3, true), btnEvent(3, false)]);
});

test("camera pad: arrasto = mouse_move; tap = clique esquerdo só no perfil Poki", () => {
  const env = boot();
  env.clearSent();
  env.fireTouch(env.elements.cameraPad, "touchstart", [{ id: 51, x: 100, y: 100 }]);
  env.fireTouch(env.elements.cameraPad, "touchmove", [{ id: 51, x: 100, y: 60 }]);
  env.flushRaf();
  env.fireTouch(env.elements.cameraPad, "touchend", [{ id: 51, x: 100, y: 60 }]);
  // -40 px * 1.6 = -64 (arrasto não deve virar clique)
  assert.deepStrictEqual(env.sent(), [moveEvent(0, -64)]);

  // No Poki, tap parado = clique esquerdo (dá para escolher jogo/menu)
  env.clearSent();
  env.fireTouch(env.elements.cameraPad, "touchstart", [{ id: 52, x: 120, y: 120 }]);
  env.fireTouch(env.elements.cameraPad, "touchend", [{ id: 52, x: 120, y: 120 }]);
  assert.deepStrictEqual(env.sent(), [btnEvent(1, true)]);
  env.flushTimers();

  // No 3D, camera pad NÃO clica (evita clique acidental ao girar câmera)
  env.gameJota().setProfile("wasd");
  env.clearSent();
  env.fireTouch(env.elements.cameraPad, "touchstart", [{ id: 53, x: 120, y: 120 }]);
  env.fireTouch(env.elements.cameraPad, "touchend", [{ id: 53, x: 120, y: 120 }]);
  assert.deepStrictEqual(env.sent(), []);
});

test("teclado do iPhone envia text e botões Enter/Backspace do modo mouse funcionam", () => {
  const env = boot();
  env.elements.textInput.value = "jota 123";
  const evt = {
    type: "submit",
    defaultPrevented: false,
    preventDefault() { evt.defaultPrevented = true; },
  };
  (env.elements.textForm.listeners.submit || []).forEach((fn) => fn(evt));
  assert.deepStrictEqual(env.sent(), [{ type: "text", text: "jota 123" }]);
  assert.strictEqual(env.elements.textInput.value, "");

  env.clearSent();
  tapButton(env, "mouseEnter");
  assert.deepStrictEqual(env.sent(), [keyEvent("Return", true), keyEvent("Return", false)]);
  env.clearSent();
  tapButton(env, "mouseBack");
  assert.deepStrictEqual(env.sent(), [keyEvent("BackSpace", true), keyEvent("BackSpace", false)]);
});

// ===========================================================================
// 7. Regressões: recursos da Fase 2 que NÃO podem quebrar
// ===========================================================================
test("regressão: token do QR persiste, gate de orientação e bloqueio de pull-to-refresh", () => {
  // Token vindo da URL do QR -> localStorage e URL do WS
  const storage = new Map();
  const env = boot({ storage, search: "?token=tok-qr-123" });
  assert.strictEqual(storage.get("game_jota_active_token"), "tok-qr-123");
  assert.match(env.ws.url, /token=tok-qr-123/);
  assert.strictEqual(env.wsInstances.length, 1);

  // Retrato sem pareamento aberto -> gate exigido; paisagem liberado
  const portrait = boot({ innerWidth: 375, innerHeight: 667 });
  assert.ok(!portrait.elements.rotateGate.classList.contains("hidden"));
  const landscape = boot({ innerWidth: 667, innerHeight: 375 });
  assert.ok(landscape.elements.rotateGate.classList.contains("hidden"));

  // Pull-to-refresh bloqueado no documento
  assert.ok((env.documentListeners.touchmove || []).length >= 1);

  // Sem token -> modal de pareamento aberto (fluxo manual 📷 QR)
  const noToken = boot({ token: false });
  assert.strictEqual(noToken.wsInstances.length, 0);
  assert.ok(!noToken.elements.pairModal.classList.contains("hidden"));
  assert.match(noToken.elements.connText.textContent, /Não pareado/);
});

test("regressão: botão 📷 QR zera token e reabre o pareamento", () => {
  const env = boot();
  assert.strictEqual(env.storage.get("game_jota_active_token"), "token-teste");
  env.fireClick(env.elements.openQrBtn);
  assert.strictEqual(env.ws.closed, true);
  assert.strictEqual(env.storage.get("game_jota_active_token"), undefined);
  assert.ok(!env.elements.pairModal.classList.contains("hidden"));
  assert.match(env.elements.connText.textContent, /Não pareado/);
});

test("regressão: re-parear manualmente não deixa WebSocket duplicado", () => {
  const env = boot();
  assert.strictEqual(env.wsInstances.length, 1);
  env.elements.manualTokenInput.value = "novo-token";
  const evt = {
    type: "submit",
    defaultPrevented: false,
    preventDefault() { evt.defaultPrevented = true; },
  };
  (env.elements.manualTokenForm.listeners.submit || []).forEach((fn) => fn(evt));
  assert.strictEqual(env.storage.get("game_jota_active_token"), "novo-token");
  assert.strictEqual(env.wsInstances.length, 2, "deve abrir um único socket novo");
  assert.strictEqual(env.wsInstances[0].closed, true);
  env.flushTimers();
  assert.strictEqual(env.wsInstances.length, 2, "socket antigo não pode reconectar");
  assert.match(env.wsInstances[1].url, /token=novo-token/);
});

test("regressão: fallback após 2 falhas de reconexão mostra o pareamento (iOS 15)", () => {
  const env = boot({ autoOpen: false });
  assert.strictEqual(env.wsInstances.length, 1);
  // 1ª falha: nunca abriu -> agenda reconexão
  env.ws.close(1006);
  assert.match(env.elements.connText.textContent, /Reconectando/);
  assert.strictEqual(env.storage.get("game_jota_active_token"), "token-teste");
  env.flushTimers();
  assert.strictEqual(env.wsInstances.length, 2, "deve tentar reconectar 1x");
  // 2ª falha: fallback -> limpa token e pede novo QR Code
  env.wsInstances[1].close(1006);
  assert.strictEqual(env.storage.get("game_jota_active_token"), undefined);
  assert.ok(!env.elements.pairModal.classList.contains("hidden"));
  assert.match(env.elements.connText.textContent, /Não pareado/);
});

test("regressão: ▶ Jogo envia open_game e Encerrar exige 2 toques", () => {
  const env = boot();
  env.clearSent();
  env.fireClick(env.elements.openGameBtn);
  assert.deepStrictEqual(env.sent(), [{ type: "open_game" }]);

  env.clearSent();
  env.fireClick(env.elements.stopBtn);
  assert.deepStrictEqual(env.sent(), [], "1º toque só confirma");
  assert.match(env.elements.stopBtn.textContent, /Confirmar/);
  env.fireClick(env.elements.stopBtn);
  assert.deepStrictEqual(env.sent(), [{ type: "stop_session" }]);
});

test("🏠 Hub solta teclas presas e solicita retorno ao Console Hub", () => {
  const env = boot();
  env.clearSent();
  stickHold(env, 0, -52);
  env.fireClick(env.elements.hubBtn);
  assert.deepStrictEqual(env.sent(), [
    keyEvent("Up", true),
    keyEvent("Up", false),
    { type: "hub" },
  ]);
});

test("regressão: modo Gamepad <-> Mouse alterna as views sem perder o WS", () => {
  const env = boot();
  assert.ok(env.elements.gamepadView.classList.contains("hidden") === false);
  assert.ok(env.elements.mouseView.classList.contains("hidden"));
  env.fireClick(env.elements.modeToggle);
  assert.ok(env.elements.gamepadView.classList.contains("hidden"));
  assert.ok(!env.elements.mouseView.classList.contains("hidden"));
  assert.strictEqual(env.wsInstances.length, 1);
  assert.strictEqual(env.ws.closed, false);
});
