/**
 * GAME-JOTA — contrato ÚNICO de mapeamento do perfil Console.
 *
 * O mesmo contrato vale para os 4 alvos (PWA iPhone 6s, PPSSPP, PCSX2, RPCS3):
 *   Analógico/D-Pad: Up/Down/Left/Right (setas)
 *   ✕ = z, ○ = x, □ = a, △ = s, L1 = q, R1 = e, Start = Return, Select = Shift_R
 *
 * O PWA envia as teclas xdotool via WebSocket; os 3 emuladores recebem essas
 * mesmas teclas no X11 da GPU. Qualquer divergência quebra o teste.
 *
 * Rodar: node --test pwa-controller/tests
 */

import {test} from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath} from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(here, '..', '..');
const CONTROLLER_SOURCE = fs.readFileSync(
  path.join(here, '..', 'controller.js'),
  'utf8',
);
const PPSSPP_INI = fs.readFileSync(
  path.join(repo, 'docker', 'console', 'config', 'ppsspp-controls.ini'),
  'utf8',
);
const PCSX2_INI = fs.readFileSync(
  path.join(repo, 'docker', 'console', 'config', 'pcsx2.ini'),
  'utf8',
);
const RPCS3_YML = fs.readFileSync(
  path.join(repo, 'docker', 'console', 'config', 'rpcs3-keyboard.yml'),
  'utf8',
);

const DPAD = ['Up', 'Down', 'Left', 'Right'];

/** Mapeamento canônico que o PWA Console envia (teclas xdotool). */
const CANONICAL = {
  dpad: {up: 'Up', down: 'Down', left: 'Left', right: 'Right'},
  cross: 'z',
  circle: 'x',
  square: 'a',
  triangle: 's',
  l1: 'q',
  r1: 'e',
  start: 'Return',
  select: 'Shift_R',
};

/** Decodifica o mapeamento do PPSSPP (device-keycode) para nomes xdotool. */
const PPSSPP_KEYCODE_TO_KEY = {
  19: 'Up',
  20: 'Down',
  21: 'Left',
  22: 'Right',
  29: 'a',
  33: 'e',
  45: 'q',
  47: 's',
  52: 'x',
  54: 'z',
  60: 'Shift_R',
  66: 'Return',
};

function consoleProfileSource() {
  const start = CONTROLLER_SOURCE.indexOf('id: "console"');
  assert.ok(start >= 0, 'perfil console ausente no controller.js');
  const end = CONTROLLER_SOURCE.indexOf('];', start);
  assert.ok(end > start, 'não achei o fim do array PROFILES');
  return CONTROLLER_SOURCE.slice(start, end);
}

function parsePwaConsole() {
  const block = consoleProfileSource();
  const stick = /stick:\s*\{\s*up:\s*"([^"]+)",\s*down:\s*"([^"]+)",\s*left:\s*"([^"]+)",\s*right:\s*"([^"]+)"/.exec(
    block,
  );
  assert.ok(stick, 'stick do perfil console não encontrado');
  const buttons = {};
  for (const logical of ['cross', 'circle', 'square', 'triangle', 'l1', 'r1', 'start', 'select']) {
    const match = new RegExp(logical + ':\\s*\\{\\s*key:\\s*"([^"]+)"').exec(block);
    assert.ok(match, 'botão ' + logical + ' do perfil console não encontrado');
    buttons[logical] = match[1];
  }
  return {
    dpad: {up: stick[1], down: stick[2], left: stick[3], right: stick[4]},
    ...buttons,
  };
}

function parsePpsspp() {
  const values = {};
  for (const line of PPSSPP_INI.split(/\r?\n/)) {
    const match = /^\s*([A-Za-z]+)\s*=\s*(\d+)-(\d+)\s*$/.exec(line);
    if (match) {
      values[match[1]] = {device: Number(match[2]), keycode: Number(match[3])};
    }
  }
  return values;
}

function parsePcsx2() {
  const section = PCSX2_INI.split('[Pad1]')[1];
  assert.ok(section, 'seção [Pad1] ausente no pcsx2.ini');
  const values = {};
  for (const line of section.split(/\r?\n/)) {
    const match = /^\s*([A-Za-z0-9]+)\s*=\s*Keyboard\/(\w+)\s*$/.exec(line);
    if (match) {
      values[match[1]] = match[2];
    }
  }
  return values;
}

function parseRpcs3() {
  const values = {};
  let inConfig = false;
  for (const line of RPCS3_YML.split(/\r?\n/)) {
    if (/^\s*Config:\s*$/.test(line)) {
      inConfig = true;
      continue;
    }
    if (!inConfig) {
      continue;
    }
    const match = /^\s{4}([^:]+):\s*(\w+)\s*$/.exec(line);
    if (match) {
      values[match[1].trim()] = match[2];
    }
  }
  return values;
}

test('PWA Console: analógico e botões batem com o contrato canônico', () => {
  const pwa = parsePwaConsole();
  assert.deepStrictEqual(pwa.dpad, CANONICAL.dpad);
  for (const logical of Object.keys(CANONICAL)) {
    if (logical === 'dpad') {
      continue;
    }
    assert.strictEqual(pwa[logical], CANONICAL[logical], 'PWA ' + logical);
  }
});

test('PPSSPP: mesmas teclas do PWA no teclado (device 1) com keycodes corretos', () => {
  const ppsspp = parsePpsspp();
  const dpadMap = {Up: 'Up', Down: 'Down', Left: 'Left', Right: 'Right'};
  for (const [pspName, xdotoolKey] of Object.entries(dpadMap)) {
    const entry = ppsspp[pspName];
    assert.ok(entry, 'PPSSPP sem ' + pspName);
    assert.strictEqual(entry.device, 1, pspName + ' deve estar no teclado (device 1)');
    assert.strictEqual(PPSSPP_KEYCODE_TO_KEY[entry.keycode], xdotoolKey, 'PPSSPP ' + pspName);
  }
  const buttons = {Cross: 'cross', Circle: 'circle', Square: 'square', Triangle: 'triangle', L: 'l1', R: 'r1', Start: 'start', Select: 'select'};
  for (const [pspName, logical] of Object.entries(buttons)) {
    const entry = ppsspp[pspName];
    assert.ok(entry, 'PPSSPP sem ' + pspName);
    assert.strictEqual(entry.device, 1, pspName + ' deve estar no teclado (device 1)');
    assert.strictEqual(
      PPSSPP_KEYCODE_TO_KEY[entry.keycode],
      CANONICAL[logical],
      'PPSSPP ' + pspName + ' deve ser ' + CANONICAL[logical],
    );
  }
});

test('PCSX2: mesmas teclas do PWA no Pad1 (teclado)', () => {
  const pcsx2 = parsePcsx2();
  assert.strictEqual(pcsx2.Up, 'Up');
  assert.strictEqual(pcsx2.Down, 'Down');
  assert.strictEqual(pcsx2.Left, 'Left');
  assert.strictEqual(pcsx2.Right, 'Right');
  assert.strictEqual(pcsx2.Cross, 'Z');
  assert.strictEqual(pcsx2.Circle, 'X');
  assert.strictEqual(pcsx2.Square, 'A');
  assert.strictEqual(pcsx2.Triangle, 'S');
  assert.strictEqual(pcsx2.L1, 'Q');
  assert.strictEqual(pcsx2.R1, 'E');
  assert.strictEqual(pcsx2.Start, 'Return');
  // PCSX2/Qt não distingue shift esquerdo/direito: Shift_R do PWA vira Shift.
  assert.strictEqual(pcsx2.Select, 'Shift');
});

test('RPCS3: mesmas teclas do PWA no Handler Keyboard', () => {
  const rpcs3 = parseRpcs3();
  assert.strictEqual(rpcs3['D-Pad Up'], 'Up');
  assert.strictEqual(rpcs3['D-Pad Down'], 'Down');
  assert.strictEqual(rpcs3['D-Pad Left'], 'Left');
  assert.strictEqual(rpcs3['D-Pad Right'], 'Right');
  assert.strictEqual(rpcs3.Cross, 'Z');
  assert.strictEqual(rpcs3.Circle, 'X');
  assert.strictEqual(rpcs3.Square, 'A');
  assert.strictEqual(rpcs3.Triangle, 'S');
  assert.strictEqual(rpcs3.L1, 'Q');
  assert.strictEqual(rpcs3.R1, 'E');
  assert.strictEqual(rpcs3.Start, 'Return');
  assert.strictEqual(rpcs3.Select, 'Shift');
});

test('todos os alvos usam o teclado como dispositivo de entrada', () => {
  for (const [name, value] of Object.entries(parsePpsspp())) {
    assert.strictEqual(value.device, 1, name + ' não está no teclado no PPSSPP');
  }
  assert.match(PCSX2_INI, /Type = DualShock2/);
  assert.match(RPCS3_YML, /Handler: Keyboard/);
});
