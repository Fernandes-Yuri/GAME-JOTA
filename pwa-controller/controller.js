(function () {
  "use strict";

  /* ===================================================================
   * GAME-JOTA PWA Controller — Fase 3 (multi-perfil)
   * Alvo: iPhone 6s / iOS 15 Safari. Código ES5-ish DE PROPÓSITO:
   * nada de let/const, arrow functions, template strings, optional
   * chaining ou APIs ES2015+ obrigatórias.
   *
   * Protocolo WebSocket (FIXO, não alterar):
   *   {"type":"key","key":"space","pressed":true|false}
   *   {"type":"mouse_move","dx":..,"dy":..}   (relativo, clamp ±200)
   *   {"type":"mouse_btn","button":1|2|3,"pressed":bool}
   *   {"type":"text","text":"..."} / {"type":"ping","ts":..}
   *   {"type":"stop_session"} / {"type":"open_game"}
   *
   * Nomes de tecla seguem o formato do xdotool (contrato Fase 3):
   * setas = Up/Down/Left/Right (NÃO "ArrowUp", o InputBridge filtra).
   * =================================================================== */

  var TOKEN_STORAGE_KEY = "game_jota_active_token";
  var PROFILE_STORAGE_KEY = "game_jota_profile";
  var DEFAULT_PROFILE_ID = "poki";
  var CLICK_HOLD_MS = 40;
  var PROTOCOL_MOUSE_CLAMP = 200;

  // -------------------------------------------------------------------
  // Perfis de mapeamento (1 toque troca; tudo via data-key dinâmico)
  // -------------------------------------------------------------------
  var PROFILES = [
    {
      id: "poki",
      label: "Poki",
      emoji: "🕹️",
      layout: "diamond",
      stickHint: "▲▼◀▶",
      cameraHint: "ARRASTE · MOVER CURSOR (toque = clique)",
      tapToClick: true,
      stick: { up: "Up", down: "Down", left: "Left", right: "Right" },
      buttons: {
        top: { key: "Escape", label: "MENU", sub: "ESC" },
        left: { key: "z", label: "A", sub: "Z" },
        right: { key: "x", label: "B", sub: "X" },
        bottom: { key: "space", label: "PULAR", sub: "ESPAÇO" },
        center: { key: "Return", label: "OK", sub: "ENTER" }
      }
    },
    {
      id: "wasd",
      label: "3D",
      emoji: "🎮",
      layout: "diamond",
      stickHint: "W A S D",
      cameraHint: "ARRASTE · GIRAR CÂMERA",
      tapToClick: false,
      stick: { up: "w", down: "s", left: "a", right: "d" },
      buttons: {
        top: { key: "Escape", label: "MENU", sub: "ESC" },
        left: { key: "Shift_L", label: "CORRER", sub: "SHIFT" },
        right: { key: "e", label: "AÇÃO", sub: "E" },
        bottom: { key: "space", label: "PULAR", sub: "ESPAÇO" },
        center: null
      }
    },
    {
      id: "console",
      label: "Console",
      emoji: "🎮",
      layout: "console",
      stickHint: "▲▼◀▶",
      cameraHint: "",
      tapToClick: false,
      stick: { up: "Up", down: "Down", left: "Left", right: "Right" },
      buttons: {
        triangle: { key: "s", label: "△", sub: "S" },
        square: { key: "a", label: "□", sub: "A" },
        circle: { key: "x", label: "○", sub: "X" },
        cross: { key: "z", label: "✕", sub: "Z" },
        l1: { key: "q", label: "L1", sub: "Q" },
        r1: { key: "e", label: "R1", sub: "E" },
        select: { key: "Shift_R", label: "SELECT", sub: "SHIFT" },
        start: { key: "Return", label: "START", sub: "ENTER" }
      }
    }
  ];

  function findProfile(id) {
    for (var i = 0; i < PROFILES.length; i++) {
      if (PROFILES[i].id === id) return PROFILES[i];
    }
    return null;
  }

  // -------------------------------------------------------------------
  // Helpers de storage / URL (try/catch: Safari modo privado)
  // -------------------------------------------------------------------
  function getParam(name) {
    var m = new RegExp("[?&]" + name + "=([^&]+)").exec(window.location.search);
    return m ? decodeURIComponent(m[1]) : "";
  }

  function safeGetItem(key) {
    try { return localStorage.getItem(key); } catch (e) { return null; }
  }

  function safeSetItem(key, value) {
    try { localStorage.setItem(key, value); } catch (e) {}
  }

  function safeRemoveItem(key) {
    try { localStorage.removeItem(key); } catch (e) {}
  }

  // Token: ?token= tem prioridade; depois localStorage (pareamento persiste)
  var urlToken = getParam("token");
  var token = urlToken || "";
  if (token) {
    safeSetItem(TOKEN_STORAGE_KEY, token);
  } else {
    token = safeGetItem(TOKEN_STORAGE_KEY) || "";
  }

  // -------------------------------------------------------------------
  // Referências DOM
  // -------------------------------------------------------------------
  var appRoot = document.getElementById("appRoot");
  var connDot = document.getElementById("connDot");
  var connText = document.getElementById("connText");
  var rttText = document.getElementById("rttText");
  var sessionInfo = document.getElementById("sessionInfo");
  var openQrBtn = document.getElementById("openQrBtn");
  var rotateBtn = document.getElementById("rotateBtn");
  var rotateGate = document.getElementById("rotateGate");
  var forceRotateBtn = document.getElementById("forceRotateBtn");
  var modeToggle = document.getElementById("modeToggle");
  var installBtn = document.getElementById("installBtn");
  var installGuide = document.getElementById("installGuide");
  var pairModal = document.getElementById("pairModal");
  var pairHint = document.getElementById("pairHint");
  var scanQrBtn = document.getElementById("scanQrBtn");
  var qrVideo = document.getElementById("qrVideo");
  var qrCanvas = document.getElementById("qrCanvas");
  var manualTokenForm = document.getElementById("manualTokenForm");
  var manualTokenInput = document.getElementById("manualTokenInput");
  var gamepadView = document.getElementById("gamepadView");
  var mouseView = document.getElementById("mouseView");
  var openGameBtn = document.getElementById("openGameBtn");
  var hubBtn = document.getElementById("hubBtn");
  var stopBtn = document.getElementById("stopBtn");

  // Perfis / layouts
  var profileCycleBtn = document.getElementById("profileCycleBtn");
  var profilePills = document.querySelectorAll("[data-profile-id]");
  var diamondCluster = document.getElementById("diamondCluster");
  var consoleCluster = document.getElementById("consoleCluster");
  var cameraPad = document.getElementById("cameraPad");
  var cameraHint = document.getElementById("cameraHint");
  var stickHint = document.getElementById("stickHint");
  var actButtons = {
    top: document.getElementById("actTop"),
    left: document.getElementById("actLeft"),
    right: document.getElementById("actRight"),
    bottom: document.getElementById("actBottom"),
    center: document.getElementById("actCenter")
  };
  var consoleButtons = {
    triangle: document.getElementById("consoleTriangle"),
    square: document.getElementById("consoleSquare"),
    circle: document.getElementById("consoleCircle"),
    cross: document.getElementById("consoleCross"),
    l1: document.getElementById("consoleL1"),
    r1: document.getElementById("consoleR1"),
    select: document.getElementById("consoleSelect"),
    start: document.getElementById("consoleStart")
  };

  // Stick / pads
  var stickBase = document.getElementById("stickBase");
  var stickKnob = document.getElementById("stickKnob");
  var touchPad = document.getElementById("touchPad");

  // -------------------------------------------------------------------
  // Estado
  // -------------------------------------------------------------------
  var ws = null;
  var qrStream = null;
  var currentStreamUrl = null;
  var reconnectTimer = null;
  var failedAttempts = 0;
  var wsEverOpened = false;
  var isMouseMode = false;
  var isRotated = false;
  var deferredInstallPrompt = null;
  var stopConfirm = false;
  var stopConfirmTimer = null;

  var currentProfile = null;
  var keyBtns = [];
  var heldKeys = {};
  var dirState = { up: false, down: false, left: false, right: false };
  var stickTouchId = null;
  var stickRadius = 52;

  // -------------------------------------------------------------------
  // Hard block pull-to-refresh / rubber-band scroll no iOS 15 Safari
  // -------------------------------------------------------------------
  document.addEventListener("touchmove", function (e) {
    if (e.target && (e.target.id === "textInput" || e.target.id === "manualTokenInput")) return;
    e.preventDefault();
  }, { passive: false });

  // -------------------------------------------------------------------
  // WebSocket (send / pressKey / releaseKey)
  // -------------------------------------------------------------------
  function send(obj) {
    if (ws && ws.readyState === 1) {
      ws.send(JSON.stringify(obj));
    }
  }

  function pressKey(key) {
    if (!key) return;
    if (heldKeys[key]) {
      heldKeys[key] += 1;
      return;
    }
    heldKeys[key] = 1;
    send({ type: "key", key: key, pressed: true });
  }

  function releaseKey(key) {
    if (!key) return;
    if (!heldKeys[key]) return;
    heldKeys[key] -= 1;
    if (heldKeys[key] <= 0) {
      delete heldKeys[key];
      send({ type: "key", key: key, pressed: false });
    }
  }

  function clearPressedClasses() {
    for (var i = 0; i < keyBtns.length; i++) {
      keyBtns[i].classList.remove("pressed");
    }
  }

  function releaseAllKeys() {
    var released = false;
    for (var k in heldKeys) {
      if (Object.prototype.hasOwnProperty.call(heldKeys, k)) {
        send({ type: "key", key: k, pressed: false });
        released = true;
      }
    }
    heldKeys = {};
    if (released) clearPressedClasses();
  }

  // Direções do analógico -> teclas do perfil ativo
  function setDir(axis, pressed) {
    if (dirState[axis] === pressed) return;
    dirState[axis] = pressed;
    if (!currentProfile || !currentProfile.stick) return;
    var key = currentProfile.stick[axis];
    if (!key) return;
    if (pressed) pressKey(key); else releaseKey(key);
  }

  function resetDirState() {
    // Solta as direções ainda pressionadas ANTES de zerar o estado local
    // (sem isso a tecla fica presa no xdotool ao soltar o analógico/trocar de perfil)
    setDir("up", false);
    setDir("down", false);
    setDir("left", false);
    setDir("right", false);
    dirState = { up: false, down: false, left: false, right: false };
    if (stickKnob && stickKnob.style) {
      stickKnob.style.transform = "translate3d(0,0,0)";
    }
  }

  // -------------------------------------------------------------------
  // Perfis: render / troca / ciclo / persistência
  // -------------------------------------------------------------------
  function setButtonContent(btn, label, sub) {
    if (!btn) return;
    btn.innerHTML =
      '<span class="btn-lbl">' + label + '</span>' +
      '<span class="btn-sub">' + sub + '</span>';
  }

  function resolveInitialProfileId() {
    var fromUrl = getParam("profile");
    if (fromUrl && findProfile(fromUrl)) {
      safeSetItem(PROFILE_STORAGE_KEY, fromUrl);
      return fromUrl;
    }
    var saved = safeGetItem(PROFILE_STORAGE_KEY);
    if (saved && findProfile(saved)) return saved;
    return DEFAULT_PROFILE_ID;
  }

  function renderProfile() {
    if (!currentProfile) return;
    var p = currentProfile;
    var isConsole = p.layout === "console";

    if (appRoot && appRoot.setAttribute) appRoot.setAttribute("data-profile", p.id);

    if (profileCycleBtn) {
      profileCycleBtn.textContent = p.emoji + " " + p.label + " ⇄";
    }
    for (var i = 0; i < profilePills.length; i++) {
      var pill = profilePills[i];
      var pillId = pill.getAttribute("data-profile-id");
      pill.classList.toggle("active", pillId === p.id);
    }

    if (stickHint) stickHint.textContent = "MOVER · " + p.stickHint;
    if (cameraHint && !isConsole) cameraHint.textContent = p.cameraHint;

    if (diamondCluster) diamondCluster.classList.toggle("hidden", isConsole);
    if (consoleCluster) consoleCluster.classList.toggle("hidden", !isConsole);
    if (cameraPad) cameraPad.classList.toggle("hidden", isConsole);

    // Cluster em diamante (Poki / 3D) — 4 slots + botão central opcional
    var slots = ["top", "left", "right", "bottom", "center"];
    for (var s = 0; s < slots.length; s++) {
      var slot = slots[s];
      var btn = actButtons[slot];
      var cfg = p.buttons[slot];
      if (!btn) continue;
      if (cfg) {
        btn.classList.remove("hidden");
        btn.setAttribute("data-key", cfg.key);
        setButtonContent(btn, cfg.label, cfg.sub);
      } else {
        btn.classList.add("hidden");
        if (btn.removeAttribute) btn.removeAttribute("data-key");
        setButtonContent(btn, "", "");
      }
    }

    // Cluster console: SEMPRE mapeado (mesmo se escondido) para que os
    // handlers sejam ligados no boot e a troca de perfil não precise rebind.
    var consoleProfile = findProfile("console");
    var consoleIds = ["triangle", "square", "circle", "cross", "l1", "r1", "select", "start"];
    for (var r = 0; r < consoleIds.length; r++) {
      var rbtn = consoleButtons[consoleIds[r]];
      var rcfg = p.buttons[consoleIds[r]] ||
        (consoleProfile ? consoleProfile.buttons[consoleIds[r]] : null);
      if (!rbtn || !rcfg) continue;
      rbtn.setAttribute("data-key", rcfg.key);
      setButtonContent(rbtn, rcfg.label, rcfg.sub);
    }
  }

  function setProfile(id) {
    var prof = findProfile(id);
    if (!prof) return false;
    if (currentProfile && currentProfile.id === prof.id) {
      renderProfile();
      return true;
    }
    // Solta tudo antes de trocar o mapa (evita tecla presa no xdotool)
    releaseAllKeys();
    resetDirState();
    currentProfile = prof;
    safeSetItem(PROFILE_STORAGE_KEY, prof.id);
    renderProfile();
    clearPressedClasses();
    return true;
  }

  function cycleProfile() {
    var idx = -1;
    for (var i = 0; i < PROFILES.length; i++) {
      if (currentProfile && PROFILES[i].id === currentProfile.id) {
        idx = i;
        break;
      }
    }
    var next = PROFILES[(idx + 1) % PROFILES.length];
    return setProfile(next.id);
  }

  // -------------------------------------------------------------------
  // Pareamento / QR / instalar PWA / orientação (mantidos)
  // -------------------------------------------------------------------
  function stopQrCamera() {
    if (qrStream) {
      var tracks = qrStream.getTracks();
      for (var i = 0; i < tracks.length; i++) tracks[i].stop();
      qrStream = null;
    }
    if (qrVideo) qrVideo.classList.add("hidden");
  }

  function showPairModal(msg) {
    if (msg && pairHint) pairHint.textContent = msg;
    if (pairModal) pairModal.classList.remove("hidden");
    checkOrientationGate();
  }

  function hidePairModal() {
    stopQrCamera();
    if (pairModal) pairModal.classList.add("hidden");
    checkOrientationGate();
  }

  function applyTokenAndConnect(newToken) {
    if (!newToken) return;
    // Extrai o token se o usuário colar a URL completa vinda do QR Code
    var m = /[?&]token=([^&]+)/.exec(newToken);
    token = m ? decodeURIComponent(m[1]) : newToken.trim();
    safeSetItem(TOKEN_STORAGE_KEY, token);
    hidePairModal();
    if (ws) {
      try { ws.close(); } catch (e) {}
    }
    connectWS();
  }

  function clearSavedToken() {
    token = "";
    safeRemoveItem(TOKEN_STORAGE_KEY);
  }

  if (manualTokenForm) {
    manualTokenForm.addEventListener("submit", function (e) {
      e.preventDefault();
      if (manualTokenInput.value) {
        applyTokenAndConnect(manualTokenInput.value);
        manualTokenInput.value = "";
      }
    });
  }

  if (scanQrBtn) {
    scanQrBtn.addEventListener("click", function () {
      if (!navigator.mediaDevices || !navigator.mediaDevices.getUserMedia) {
        pairHint.textContent = "Câmera no Safari exige HTTPS — use 'Vincular à TV agora (1 toque)' acima ou cole o código!";
        return;
      }
      navigator.mediaDevices.getUserMedia({ video: { facingMode: "environment" } }).then(function (stream) {
        qrStream = stream;
        qrVideo.srcObject = stream;
        qrVideo.setAttribute("playsinline", "true");
        qrVideo.classList.remove("hidden");
        qrVideo.play();
        pairHint.textContent = "Aponte a câmera para o QR Code na TV...";

        var ctx = qrCanvas ? qrCanvas.getContext("2d") : null;
        var scanLoop = function () {
          if (!qrStream) return;
          if (qrVideo.readyState === qrVideo.HAVE_ENOUGH_DATA && ctx && typeof window.jsQR === "function") {
            qrCanvas.width = qrVideo.videoWidth;
            qrCanvas.height = qrVideo.videoHeight;
            ctx.drawImage(qrVideo, 0, 0, qrCanvas.width, qrCanvas.height);
            var imgData = ctx.getImageData(0, 0, qrCanvas.width, qrCanvas.height);
            var code = window.jsQR(imgData.data, imgData.width, imgData.height);
            if (code && code.data) {
              applyTokenAndConnect(code.data);
              return;
            }
          }
          requestAnimationFrame(scanLoop);
        };
        requestAnimationFrame(scanLoop);
      }).catch(function () {
        pairHint.textContent = "Permissão de câmera negada ou HTTP — use 'Vincular à TV agora (1 toque)'!";
      });
    });
  }

  // Esconde "Instalar" se já estiver rodando como PWA instalado (standalone)
  var isStandalone = window.navigator.standalone === true ||
    (window.matchMedia && window.matchMedia("(display-mode: standalone)").matches);
  if (isStandalone && installBtn) {
    installBtn.classList.add("hidden");
  }

  window.addEventListener("beforeinstallprompt", function (e) {
    e.preventDefault();
    deferredInstallPrompt = e;
  });

  if (installBtn) {
    installBtn.addEventListener("click", function () {
      // Remove ?token=... da URL para o Add-to-Home-Screen salvar /controller limpo
      if (window.history && window.history.replaceState) {
        window.history.replaceState({}, "", "/controller");
      }
      if (deferredInstallPrompt) {
        deferredInstallPrompt.prompt();
        deferredInstallPrompt = null;
        return;
      }
      if (installGuide) {
        installGuide.classList.toggle("hidden");
      }
    });
  }

  function checkOrientationGate() {
    if (!rotateGate) return;
    var isPortrait = window.innerHeight > window.innerWidth;
    var pairOpen = pairModal && !pairModal.classList.contains("hidden");
    // Exige paisagem (física OU girada via CSS) antes de liberar o controle
    if (!pairOpen && isPortrait && !isRotated) {
      rotateGate.classList.remove("hidden");
    } else {
      rotateGate.classList.add("hidden");
    }
  }

  window.addEventListener("resize", checkOrientationGate);
  window.addEventListener("orientationchange", function () {
    setTimeout(checkOrientationGate, 150);
  });

  // Botão Girar 90° (funciona mesmo com Rotation Lock ligado no iOS)
  function toggleRotate() {
    isRotated = !isRotated;
    if (appRoot) appRoot.classList.toggle("rotated", isRotated);
    if (rotateBtn) rotateBtn.classList.toggle("active", isRotated);
    checkOrientationGate();
  }
  if (rotateBtn) rotateBtn.addEventListener("click", toggleRotate);
  if (forceRotateBtn) {
    forceRotateBtn.addEventListener("click", function () {
      if (!isRotated) toggleRotate();
    });
  }

  // Quando CSS-girado 90° no sentido horário: +Y da tela vira +X local e -X vira +Y
  function mapDelta(rawDx, rawDy) {
    if (!isRotated) return { dx: rawDx, dy: rawDy };
    return { dx: rawDy, dy: -rawDx };
  }

  function fmtTime(sec) {
    var m = Math.floor(sec / 60);
    var s = sec % 60;
    return (m < 10 ? "0" : "") + m + ":" + (s < 10 ? "0" : "") + s;
  }

  if (openQrBtn) {
    openQrBtn.addEventListener("click", function () {
      clearSavedToken();
      if (ws) { try { ws.close(); } catch (e) {} }
      showPairModal("Escaneie o novo QR Code exibido na TV:");
    });
  }

  // -------------------------------------------------------------------
  // Conexão WS + reconexão (mantido; fallback após 2 falhas Safari)
  // -------------------------------------------------------------------
  function connectWS() {
    // Cancela reconexões pendentes e descarta o socket anterior sem
    // disparar onclose (evita conexão duplicada ao re-parear manualmente).
    if (reconnectTimer) {
      clearTimeout(reconnectTimer);
      reconnectTimer = null;
    }
    if (ws) {
      try {
        ws.onopen = null;
        ws.onmessage = null;
        ws.onclose = null;
        ws.onerror = null;
        ws.close();
      } catch (e) {}
      ws = null;
    }
    var proto = window.location.protocol === "https:" ? "wss://" : "ws://";
    var url = proto + window.location.host + "/ws/controller?token=" + encodeURIComponent(token);
    wsEverOpened = false;
    ws = new WebSocket(url);

    ws.onopen = function () {
      wsEverOpened = true;
      failedAttempts = 0;
      if (connDot) connDot.className = "dot online";
      if (connText) connText.textContent = "Conectado";
    };

    ws.onmessage = function (ev) {
      try {
        var msg = JSON.parse(ev.data);
        if (msg.type === "pong" && msg.ts) {
          var rtt = Date.now() - msg.ts;
          if (rttText) rttText.textContent = rtt + " ms";
          if (typeof msg.elapsed_sec === "number" && sessionInfo) {
            sessionInfo.textContent = fmtTime(msg.elapsed_sec) + " · $" + Number(msg.estimated_cost_usd || 0).toFixed(3);
          }
          updateGameButton(msg.stage, msg.stream_url);
        } else if (msg.type === "hello" && msg.status) {
          if (sessionInfo) {
            sessionInfo.textContent = fmtTime(msg.status.elapsed_sec || 0) + " · $" + Number(msg.status.estimated_cost_usd || 0).toFixed(3);
          }
          updateGameButton(msg.status.stage, msg.status.stream_url);
        } else if (msg.type === "status" && msg.status && msg.status.stage === "IDLE") {
          clearSavedToken();
          updateGameButton("IDLE", null);
          if (stopBtn) stopBtn.textContent = "Encerrar";
          if (ws) { try { ws.close(); } catch (e) {} }
          if (connDot) connDot.className = "dot offline";
          if (connText) connText.textContent = "Sessão encerrada";
          showPairModal("Sessão encerrada com sucesso! Leia o novo QR Code ou vincule novamente:");
        }
      } catch (e) {}
    };

    ws.onclose = function (ev) {
      if (connDot) connDot.className = "dot offline";
      if (!wsEverOpened) {
        failedAttempts += 1;
      }
      if (!token || ev.code === 4401 || failedAttempts >= 2) {
        failedAttempts = 0;
        clearSavedToken();
        if (connText) connText.textContent = "Não pareado";
        showPairModal("Sessão encerrada ou expirada. Leia o novo QR Code para vincular:");
      } else {
        if (connText) connText.textContent = "Reconectando...";
        clearTimeout(reconnectTimer);
        reconnectTimer = setTimeout(connectWS, 1500);
      }
    };
  }

  setInterval(function () {
    if (ws && ws.readyState === 1) {
      send({ type: "ping", ts: Date.now() });
    }
  }, 2000);

  // -------------------------------------------------------------------
  // ▶ Jogo / Encerrar (two-tap) — mantidos
  // -------------------------------------------------------------------
  if (openGameBtn) {
    openGameBtn.addEventListener("click", function () {
      send({ type: "open_game" });
      if (currentStreamUrl) {
        window.open(currentStreamUrl, "_blank");
      }
    });
  }

  if (hubBtn) {
    hubBtn.addEventListener("click", function () {
      releaseAllKeys();
      send({ type: "hub" });
    });
  }

  function updateGameButton(stage, streamUrl) {
    currentStreamUrl = streamUrl || null;
    if (!openGameBtn) return;
    if (stage === "READY" && streamUrl) {
      openGameBtn.classList.remove("hidden");
    } else {
      openGameBtn.classList.add("hidden");
    }
  }

  // Alterna Gamepad <-> Mouse (independente do perfil ativo)
  if (modeToggle) {
    modeToggle.addEventListener("click", function () {
      isMouseMode = !isMouseMode;
      if (gamepadView) gamepadView.classList.toggle("hidden", isMouseMode);
      if (mouseView) mouseView.classList.toggle("hidden", !isMouseMode);
      modeToggle.textContent = isMouseMode ? "🖱️ Mouse" : "🎮 Gamepad";
    });
  }

  if (stopBtn) {
    stopBtn.addEventListener("click", function () {
      if (!stopConfirm) {
        stopConfirm = true;
        stopBtn.classList.add("confirm");
        stopBtn.textContent = "Confirmar encerrar?";
        clearTimeout(stopConfirmTimer);
        stopConfirmTimer = setTimeout(function () {
          stopConfirm = false;
          stopBtn.classList.remove("confirm");
          stopBtn.textContent = "Encerrar";
        }, 4000);
        return;
      }
      stopConfirm = false;
      stopBtn.classList.remove("confirm");
      stopBtn.textContent = "Encerrando...";
      send({ type: "stop_session" });
    });
  }

  // -------------------------------------------------------------------
  // Analógico virtual -> perfil ativo (multi-touch seguro no iOS 15)
  // -------------------------------------------------------------------
  function updateStick(clientX, clientY) {
    if (!stickBase) return;
    var rect = stickBase.getBoundingClientRect();
    var cx = rect.left + rect.width / 2;
    var cy = rect.top + rect.height / 2;
    var mapped = mapDelta(clientX - cx, clientY - cy);
    var dx = mapped.dx;
    var dy = mapped.dy;
    var dist = Math.sqrt(dx * dx + dy * dy);
    if (dist > stickRadius) {
      dx = (dx / dist) * stickRadius;
      dy = (dy / dist) * stickRadius;
    }
    if (stickKnob) stickKnob.style.transform = "translate3d(" + dx + "px," + dy + "px,0)";
    var dead = 14;
    setDir("up", dy < -dead);
    setDir("down", dy > dead);
    setDir("left", dx < -dead);
    setDir("right", dx > dead);
  }

  function resetStick() {
    stickTouchId = null;
    resetDirState();
  }

  if (stickBase) {
    stickBase.addEventListener("touchstart", function (e) {
      e.preventDefault();
      if (stickTouchId === null && e.changedTouches.length > 0) {
        var t = e.changedTouches[0];
        stickTouchId = t.identifier;
        updateStick(t.clientX, t.clientY);
      }
    }, { passive: false });

    stickBase.addEventListener("touchmove", function (e) {
      e.preventDefault();
      for (var i = 0; i < e.changedTouches.length; i++) {
        var t = e.changedTouches[i];
        if (t.identifier === stickTouchId) {
          updateStick(t.clientX, t.clientY);
          break;
        }
      }
    }, { passive: false });

    function endStick(e) {
      for (var i = 0; i < e.changedTouches.length; i++) {
        if (e.changedTouches[i].identifier === stickTouchId) {
          resetStick();
          break;
        }
      }
    }
    stickBase.addEventListener("touchend", endStick, { passive: false });
    stickBase.addEventListener("touchcancel", endStick, { passive: false });
  }

  // -------------------------------------------------------------------
  // Touchpad / camera pad: mouse_move relativo, coalescido via rAF,
  // clamp ±200 por mensagem (protocolo) e sem perder excedente.
  // tap (1 dedo) = clique esquerdo; 2 dedos tap = clique direito.
  // -------------------------------------------------------------------
  function bindTrackpad(el, opts) {
    if (!el) return;
    var sensitivity = opts && typeof opts.sensitivity === "number" ? opts.sensitivity : 1.4;
    var tapClickOpt = opts && opts.tapClick;
    var twoFingerRightClick = opts && opts.twoFingerRight;

    var activeId = null;
    var lastX = 0;
    var lastY = 0;
    var movedPx = 0;
    var multiTouch = false;
    var accumX = 0;
    var accumY = 0;
    var rafPending = false;

    var raf = window.requestAnimationFrame ||
      function (cb) { return setTimeout(cb, 16); };

    function tapEnabled() {
      if (typeof tapClickOpt === "function") return !!tapClickOpt();
      return !!tapClickOpt;
    }

    function flushMove() {
      var dx = accumX;
      var dy = accumY;
      accumX = 0;
      accumY = 0;
      // Enquanto houver excedente, manda blocos dentro do clamp do backend
      while (Math.abs(dx) >= 1 || Math.abs(dy) >= 1) {
        var sx = Math.round(dx);
        var sy = Math.round(dy);
        if (sx > PROTOCOL_MOUSE_CLAMP) sx = PROTOCOL_MOUSE_CLAMP;
        if (sx < -PROTOCOL_MOUSE_CLAMP) sx = -PROTOCOL_MOUSE_CLAMP;
        if (sy > PROTOCOL_MOUSE_CLAMP) sy = PROTOCOL_MOUSE_CLAMP;
        if (sy < -PROTOCOL_MOUSE_CLAMP) sy = -PROTOCOL_MOUSE_CLAMP;
        if (sx === 0 && sy === 0) break;
        send({ type: "mouse_move", dx: sx, dy: sy });
        dx -= sx;
        dy -= sy;
      }
    }

    function scheduleFlush() {
      if (rafPending) return;
      rafPending = true;
      raf(function () {
        rafPending = false;
        flushMove();
      });
    }

    function click(buttonNum) {
      send({ type: "mouse_btn", button: buttonNum, pressed: true });
      setTimeout(function () {
        send({ type: "mouse_btn", button: buttonNum, pressed: false });
      }, CLICK_HOLD_MS);
    }

    el.addEventListener("touchstart", function (e) {
      e.preventDefault();
      if (activeId === null && e.changedTouches.length > 0) {
        var t = e.changedTouches[0];
        activeId = t.identifier;
        lastX = t.clientX;
        lastY = t.clientY;
        movedPx = 0;
        multiTouch = !!(e.touches && e.touches.length > 1);
      } else if (e.touches && e.touches.length > 1) {
        multiTouch = true;
      }
    }, { passive: false });

    el.addEventListener("touchmove", function (e) {
      e.preventDefault();
      for (var i = 0; i < e.changedTouches.length; i++) {
        var t = e.changedTouches[i];
        if (t.identifier === activeId) {
          var rawDx = t.clientX - lastX;
          var rawDy = t.clientY - lastY;
          lastX = t.clientX;
          lastY = t.clientY;
          movedPx += Math.abs(rawDx) + Math.abs(rawDy);
          var m = mapDelta(rawDx, rawDy);
          accumX += m.dx * sensitivity;
          accumY += m.dy * sensitivity;
          if (Math.abs(accumX) >= 1 || Math.abs(accumY) >= 1) scheduleFlush();
          break;
        }
      }
    }, { passive: false });

    function onEnd(e) {
      for (var i = 0; i < e.changedTouches.length; i++) {
        if (e.changedTouches[i].identifier === activeId) {
          activeId = null;
          flushMove(); // manda o resíduo antes do clique
          if (multiTouch) {
            if (movedPx < 10 && twoFingerRightClick) click(3);
          } else if (movedPx < 10 && tapEnabled()) {
            click(1);
          }
          multiTouch = false;
          break;
        }
      }
    }
    el.addEventListener("touchend", onEnd, { passive: false });
    el.addEventListener("touchcancel", onEnd, { passive: false });
  }

  // Pad de câmera (lado direito do gamepad): arrasta = mouse/câmera.
  // No perfil Poki, 1 toque parado = clique esquerdo (navegar no site).
  bindTrackpad(cameraPad, {
    sensitivity: 1.6,
    tapClick: function () { return !!(currentProfile && currentProfile.tapToClick); },
    twoFingerRight: false
  });

  // Touchpad do modo mouse: arrastar = cursor; tap = clique esquerdo;
  // 2 dedos tap = clique direito; botões dedicados continuam existindo.
  bindTrackpad(touchPad, {
    sensitivity: 1.4,
    tapClick: true,
    twoFingerRight: true
  });

  // -------------------------------------------------------------------
  // Botões de ação / teclado (todos os [data-key], mapa lido em runtime)
  // -------------------------------------------------------------------
  function bindKeyButtons() {
    keyBtns = document.querySelectorAll("[data-key]");
    for (var i = 0; i < keyBtns.length; i++) {
      (function (btn) {
        function down(e) {
          if (e && e.preventDefault) e.preventDefault();
          var key = btn.getAttribute("data-key");
          if (!key) return;
          btn.classList.add("pressed");
          pressKey(key);
        }
        function up(e) {
          if (e && e.preventDefault) e.preventDefault();
          var key = btn.getAttribute("data-key");
          btn.classList.remove("pressed");
          if (key) releaseKey(key);
        }
        btn.addEventListener("touchstart", down, { passive: false });
        btn.addEventListener("touchend", up, { passive: false });
        btn.addEventListener("touchcancel", up, { passive: false });
        btn.addEventListener("mousedown", down);
        btn.addEventListener("mouseup", up);
        btn.addEventListener("mouseleave", up);
      })(keyBtns[i]);
    }
  }

  // Botões dedicados de clique (modo mouse)
  function bindMouseBtn(id, buttonNum) {
    var btn = document.getElementById(id);
    if (!btn) return;
    function down(e) {
      if (e && e.preventDefault) e.preventDefault();
      send({ type: "mouse_btn", button: buttonNum, pressed: true });
    }
    function up(e) {
      if (e && e.preventDefault) e.preventDefault();
      send({ type: "mouse_btn", button: buttonNum, pressed: false });
    }
    btn.addEventListener("touchstart", down, { passive: false });
    btn.addEventListener("touchend", up, { passive: false });
    btn.addEventListener("touchcancel", up, { passive: false });
    btn.addEventListener("mousedown", down);
    btn.addEventListener("mouseup", up);
  }
  bindMouseBtn("leftClick", 1);
  bindMouseBtn("rightClick", 3);

  // Teclado nativo do iPhone -> texto
  var textForm = document.getElementById("textForm");
  var textInput = document.getElementById("textInput");
  if (textForm && textInput) {
    textForm.addEventListener("submit", function (e) {
      e.preventDefault();
      var val = textInput.value;
      if (val) {
        send({ type: "text", text: val });
        textInput.value = "";
      }
    });
  }

  // -------------------------------------------------------------------
  // Troca de perfil no HUD (1 toque: ciclo ou pílula direta)
  // -------------------------------------------------------------------
  if (profileCycleBtn) {
    profileCycleBtn.addEventListener("click", function (e) {
      if (e && e.preventDefault) e.preventDefault();
      cycleProfile();
    });
  }
  for (var pi = 0; pi < profilePills.length; pi++) {
    (function (pill) {
      pill.addEventListener("click", function (e) {
        if (e && e.preventDefault) e.preventDefault();
        setProfile(pill.getAttribute("data-profile-id"));
      });
    })(profilePills[pi]);
  }

  // -------------------------------------------------------------------
  // API de debug/observabilidade (usada pelos testes Node ; inofensiva)
  // -------------------------------------------------------------------
  window.GameJota = {
    version: "3.0.0",
    profiles: PROFILES,
    getProfile: function () { return currentProfile; },
    getProfileId: function () { return currentProfile ? currentProfile.id : null; },
    setProfile: setProfile,
    cycleProfile: cycleProfile,
    pressedKeys: function () {
      var out = [];
      for (var k in heldKeys) {
        if (Object.prototype.hasOwnProperty.call(heldKeys, k)) out.push(k);
      }
      out.sort();
      return out;
    }
  };

  // -------------------------------------------------------------------
  // Boot: perfil salvo -> bindings -> conexão WS
  // -------------------------------------------------------------------
  currentProfile = findProfile(resolveInitialProfileId());
  renderProfile();
  bindKeyButtons();

  if (token) {
    connectWS();
    checkOrientationGate();
  } else {
    if (connText) connText.textContent = "Não pareado";
    showPairModal("Toque abaixo para vincular o controle à sessão atual da TV:");
  }
})();
