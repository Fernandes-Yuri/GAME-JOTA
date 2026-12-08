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
 * Rodar: node --test win-controller/tests/console.test.mjs
 */

import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const CONTROLLER_SOURCE = fs.readFileSync(path.join(here, "..", "pwa", "controller.js"), "utf8");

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
  "quickKbdBtn", "virtualKbd", "vkbdCloseBtn", "spellingCard", "voiceOrb", "voiceToast",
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
    "qrVideo", "qrCanvas", "consoleCluster", "virtualKbd", "spellingCard", "voiceToast", "hudDrawer"].forEach((id) => {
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

  ensureElement("shutdownButton").setAttribute("data-system","shutdown");
  const requests=[];
  function FakeXHR() {}
  FakeXHR.prototype.open=function(method,path){this.method=method;this.path=path;};
  FakeXHR.prototype.setRequestHeader=function(){};
  FakeXHR.prototype.send = function (body) {
    requests.push({ method: this.method, path: this.path, body: typeof body === "string" ? JSON.parse(body) : body });
    if (options.onRequest) options.onRequest(this);
  };
  const document = {
    getElementById(id) { return ensureElement(id); },
    querySelectorAll(selector) {
      if (selector === "[data-key]") {
        return Object.values(elements).filter((el) => el.getAttribute("data-key"));
      }
      if (selector === "[data-profile-id]") {
        return Object.values(elements).filter((el) => el.getAttribute("data-profile-id"));
      }
      if (selector === "[data-system]") return [ensureElement("shutdownButton")];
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
    XMLHttpRequest: FakeXHR,
    setTimeout: fakeSetTimeout,
    clearTimeout: fakeClearTimeout,
    setInterval() { return 0; },
    clearInterval() {},
    requestAnimationFrame: fakeRaf,
    cancelAnimationFrame() {},
    ...options.globals,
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
    requests,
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


test("Console v2 reconnects indefinitely and retains pairing", () => {
 const e=boot({autoOpen:false});
 for(let i=0;i<8;i++){e.wsInstances.at(-1).close();e.flushTimers();}
 assert.equal(e.storage.get("game_jota_active_token"),"token-teste");
 assert.equal(e.wsInstances.length,9);
});
test("context keeps Roblox controller by default and switches only when Auto is enabled", () => {
 const e=boot(); const context=(app,window,title="window")=>e.wsInstances.at(-1).onmessage({data:JSON.stringify({type:"context",app,window,title})});
 // Default (Auto OFF): desktop/browser windows do NOT yank user to Windows mouse mode
 context("browser",1);assert.equal(e.elements.mouseView.classList.contains("hidden"),true);
 assert.equal(e.gameJota().getProfileId(),"wasd");
 // Enable Auto: now context switching respects manual selection until a real window change
 e.fireClick(e.elements.autoBtn);e.wsInstances.at(-1).open();
 context("roblox",2);assert.equal(e.gameJota().getProfileId(),"wasd");
 e.gameJota().setProfile("poki");context("roblox",2,"changed title");assert.equal(e.gameJota().getProfileId(),"poki");
 context("emulator",3);assert.equal(e.gameJota().getProfileId(),"console");
 context("browser",4);assert.equal(e.elements.mouseView.classList.contains("hidden"),false);
 e.fireClick(e.elements.autoBtn);context("roblox",5);assert.equal(e.gameJota().getProfileId(),"console");
});
test("camera releases immediately after final movement; attack uses mouse", () => {
 const e=boot();e.gameJota().setProfile("wasd");e.clearSent();
 e.fireTouch(e.elements.cameraPad,"touchstart",[{x:0,y:0}]);
 e.fireTouch(e.elements.cameraPad,"touchmove",[{x:20,y:10}]);
 e.fireTouch(e.elements.cameraPad,"touchend",[{x:20,y:10}]);e.flushRaf();
 assert.equal(e.sent()[0].type,"camera_drag");assert.equal(e.sent()[0].active,true);
 assert.equal(e.sent().at(-1).type,"camera_drag");assert.equal(e.sent().at(-1).active,false);
 e.clearSent();e.fireTouch(e.elements.actCenter,"touchstart",[{}]);e.fireTouch(e.elements.actCenter,"touchend",[{}]);
 assert.deepEqual(JSON.parse(JSON.stringify(e.sent())),[{type:"mouse_btn",button:1,pressed:true},{type:"mouse_btn",button:1,pressed:false}]);
});
test("visibility resume reconnects a closed socket",()=>{
 const e=boot(); e.ws.close();e.documentListeners.visibilitychange.forEach(fn=>fn());assert.equal(e.wsInstances.length,2);
});

test("shutdown requires two taps within confirmation timeout",()=>{
 const e=boot();const btn=e.elements.shutdownButton;
 e.fireClick(btn);assert.equal(e.requests.length,0);
 e.flushTimers();e.fireClick(btn);assert.equal(e.requests.length,0);
 e.fireClick(btn);assert.deepEqual(e.requests,[{method:"POST",path:"/api/system",body:{action:"shutdown"}}]);
});

test("Roblox touchpad: 2 taps = instant left click, no right-click submenu on multi-tap",()=>{
 const e=boot();e.gameJota().setProfile("wasd");
 const tap=()=>{e.fireTouch(e.elements.cameraPad,"touchstart",[{x:10,y:10}]);e.fireTouch(e.elements.cameraPad,"touchend",[{x:10,y:10}]);};
 // 1 tap -> nothing
 e.clearSent();tap();e.flushTimers();
 assert.deepEqual(e.sent(),[]);
 // 2 taps -> instant left click (button 1), no camera_drag
 e.clearSent();tap();tap();e.flushTimers();
 assert.deepEqual(JSON.parse(JSON.stringify(e.sent())),[
  {type:"mouse_btn",button:1,pressed:true},
  {type:"mouse_btn",button:1,pressed:false},
 ]);
 // 3 rapid taps -> never sends right click (button 3)
 e.clearSent();tap();tap();tap();e.flushTimers();
 assert.equal(e.sent().some(m=>m.type==="mouse_btn"&&m.button===3),false);
});

test("opening the virtual keyboard releases the stick until the keyboard closes", () => {
  const e = boot();
  const { appRoot, quickKbdBtn, virtualKbd, vkbdCloseBtn, spellingCard, stickBase, stickKnob } = e.elements;
  const heldTouch = [{ id: 1, x: 78, y: 10 }];
  e.fireTouch(stickBase, "touchstart", heldTouch);
  assert.deepEqual(e.sent(), [{ type: "key", key: "w", pressed: true }]);

  e.fireClick(quickKbdBtn);
  assert.equal(appRoot.classList.contains("kbd-open"), true);
  assert.equal(virtualKbd.classList.contains("hidden"), false);
  assert.equal(spellingCard.classList.contains("with-kbd"), true);
  assert.equal(stickBase.classList.contains("active"), false);
  assert.equal(stickKnob.style.transform, "translate3d(0,0,0)");
  e.fireTouch(stickBase, "touchmove", heldTouch);
  assert.deepEqual(e.sent().slice(1), [{ type: "key", key: "w", pressed: false }]);

  e.fireClick(vkbdCloseBtn);
  assert.equal(appRoot.classList.contains("kbd-open"), false);
  assert.equal(virtualKbd.classList.contains("hidden"), true);
  assert.equal(spellingCard.classList.contains("with-kbd"), false);
  e.fireTouch(stickBase, "touchstart", heldTouch);
  assert.deepEqual(e.sent().at(-1), { type: "key", key: "w", pressed: true });
});

test("ignored audio resumes listening immediately and keeps the voice toast hidden", async () => {
  let now = 1000;
  const processor = { connect() {} };
  const voiceRequests = [];
  class FakeAudioContext {
    createMediaStreamSource() { return { connect() {} }; }
    createScriptProcessor() { return processor; }
    createGain() { return { gain: {}, connect() {} }; }
  }
  const e = boot({
    globals: {
      AudioContext: FakeAudioContext,
      Blob,
      Date: { now: () => now },
      navigator: { mediaDevices: { getUserMedia: async () => ({}) } },
    },
    onRequest(xhr) { voiceRequests.push(xhr); },
  });
  const { voiceOrb, voiceToast } = e.elements;
  e.fireTouch(voiceOrb, "touchstart", [{ id: 1 }]);
  e.fireTouch(voiceOrb, "touchend", [{ id: 1 }]);
  await Promise.resolve();

  function feedAudio(value, advance) {
    now += advance;
    const samples = new Float32Array(4096).fill(value);
    processor.onaudioprocess({ inputBuffer: { getChannelData: () => samples } });
  }

  const responses = [
    { provider: "ignored", transcript: "Pai, olha isso", reply: "" },
    { provider: "ignored", transcript: "TV ao fundo", reply: "Texto descartado" },
    { provider: "groq-stt", transcript: "", reply: "" },
    { provider: "groq", transcript: "Oi, Íris", reply: "Oi!" },
  ];
  for (const [i, response] of responses.entries()) {
    feedAudio(0.2, 100);
    feedAudio(0.2, 400);
    feedAudio(0, 1100);
    assert.equal(voiceRequests.length, i + 1);
    assert.equal(voiceRequests[i].path, "/api/voice");
    assert.equal(voiceOrb.classList.contains("thinking"), true);
    assert.equal(voiceToast.classList.contains("hidden"), true);

    const xhr = voiceRequests[i];
    xhr.status = 200;
    xhr.responseText = JSON.stringify(response);
    xhr.onload();
    const silent = response.provider === "ignored" || response.reply === "";
    assert.equal(voiceOrb.classList.contains("listening"), silent);
    assert.equal(voiceOrb.classList.contains("speaking"), !silent);
    assert.equal(voiceToast.classList.contains("hidden"), silent);
  }
});

test("HUD overflow drawer, mic-active edge guard, and rotated viewport clamping", async () => {
  const processor = { connect() {} };
  class FakeAudioContext {
    createMediaStreamSource() { return { connect() {} }; }
    createScriptProcessor() { return processor; }
    createGain() { return { gain: {}, connect() {} }; }
  }
  const e = boot({
    innerWidth: 375,
    innerHeight: 667,
    globals: {
      AudioContext: FakeAudioContext,
      navigator: { mediaDevices: { getUserMedia: async () => ({ getTracks: () => [{ stop() {} }] }) } },
    },
  });
  const { appRoot, hudMoreBtn, hudDrawer, forceRotateBtn, voiceOrb } = e.elements;

  // Forced rotation clamps appRoot dimensions strictly to 667x375
  e.fireClick(forceRotateBtn);
  assert.equal(appRoot.classList.contains("rotated"), true);
  assert.equal(appRoot.style.width, "667px");
  assert.equal(appRoot.style.height, "375px");

  // HUD overflow drawer opens and closes
  assert.equal(hudDrawer.classList.contains("hidden"), true);
  e.fireClick(hudMoreBtn);
  assert.equal(hudDrawer.classList.contains("hidden"), false);
  e.fireClick(hudMoreBtn);
  assert.equal(hudDrawer.classList.contains("hidden"), true);

  // Activating mic adds mic-active class (shifts safe edges away from iOS yellow mic bar), stopping removes it
  e.fireTouch(voiceOrb, "touchstart", [{ id: 1 }]);
  e.fireTouch(voiceOrb, "touchend", [{ id: 1 }]);
  await Promise.resolve();
  assert.equal(appRoot.classList.contains("mic-active"), true);

  e.fireTouch(voiceOrb, "touchstart", [{ id: 2 }]);
  e.fireTouch(voiceOrb, "touchend", [{ id: 2 }]);
  assert.equal(appRoot.classList.contains("mic-active"), false);
});
