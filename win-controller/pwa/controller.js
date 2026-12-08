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
  var DEFAULT_PROFILE_ID = "wasd";
  var CLICK_HOLD_MS = 40;
  var PROTOCOL_MOUSE_CLAMP = 200;
  var DOUBLE_TAP_MS = 320;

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
      cameraHint: "ARRASTE · MOVER CURSOR (2 toques = clique)",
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
      label: "Roblox 3D",
      emoji: "🎮",
      layout: "diamond",
      stickHint: "W A S D",
      cameraHint: "ARRASTE · CÂMERA · 2× CLIQUE",
      tapToClick: false,
      stick: { up: "w", down: "s", left: "a", right: "d" },
      buttons: {
        top: { key: "q", label: "DASH", sub: "Q" },
        left: { key: "Shift_L", label: "CORRER", sub: "SHIFT" },
        right: { key: "e", label: "AÇÃO", sub: "E" },
        bottom: { key: "space", label: "PULAR", sub: "ESPAÇO" },
        center: { key: "mouse1", label: "ATAQUE", sub: "CLIQUE" }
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
  var wsOpenedAt = 0;
  var wsEverOpened = false;
  var isMouseMode = false;
  var isRotated = false;
  var deferredInstallPrompt = null;
  var stopConfirm = false;
  var stopConfirmTimer = null;

  var currentProfile = null;
  var keyBtns = [];
  var padResetters = [];
  var lastReceived = Date.now();
  var heldKeys = {};
  var dirState = { up: false, down: false, left: false, right: false };
  var stickTouchId = null;
  var stickRadius = 52;

  // -------------------------------------------------------------------
  // Hard block pull-to-refresh / rubber-band scroll no iOS 15 Safari
  // -------------------------------------------------------------------
  document.addEventListener("touchmove", function (e) {
    if (e.target && (e.target.id === "textInput" || e.target.id === "manualTokenInput" || e.target.id === "quickTextInput")) return;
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
    send(key === "mouse1" ? {type:"mouse_btn", button:1, pressed:true} : { type: "key", key: key, pressed: true });
  }

  function releaseKey(key) {
    if (!key) return;
    if (!heldKeys[key]) return;
    heldKeys[key] -= 1;
    if (heldKeys[key] <= 0) {
      delete heldKeys[key];
      send(key === "mouse1" ? {type:"mouse_btn", button:1, pressed:false} : { type: "key", key: key, pressed: false });
    }
  }

  function clearPressedClasses() {
    for (var i = 0; i < keyBtns.length; i++) {
      keyBtns[i].classList.remove("pressed");
    }
  }

  function releaseAllKeys() {
    for (var pr=0;pr<padResetters.length;pr++) padResetters[pr]();
    send({type:"release_all"});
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
    var vw = window.innerWidth || 667;
    var vh = window.innerHeight || 375;
    if (window.visualViewport) {
      if (window.visualViewport.width && window.visualViewport.width < vw) vw = Math.floor(window.visualViewport.width);
      if (window.visualViewport.height && window.visualViewport.height < vh) vh = Math.floor(window.visualViewport.height);
    }
    if (appRoot) {
      appRoot.style.width = (isRotated ? vh : vw) + "px";
      appRoot.style.height = (isRotated ? vw : vh) + "px";
    }
    if (!rotateGate) return;
    var isPortrait = vh > vw;
    var pairOpen = pairModal && !pairModal.classList.contains("hidden");
    // Exige paisagem (física OU girada via CSS) antes de liberar o controle
    if (!pairOpen && isPortrait && !isRotated) {
      rotateGate.classList.remove("hidden");
    } else {
      rotateGate.classList.add("hidden");
    }
  }

  window.addEventListener("resize", checkOrientationGate);
  if (window.visualViewport && window.visualViewport.addEventListener) {
    window.visualViewport.addEventListener("resize", checkOrientationGate);
  }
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
    wsOpenedAt = 0;
    lastReceived = Date.now();
    ws = new WebSocket(url);

    ws.onopen = function () {
      wsEverOpened = true;
      wsOpenedAt = Date.now();
      lastReceived = wsOpenedAt;
      if (connDot) connDot.className = "dot online";
      if (connText) {
        connText.textContent = "OK";
        connText.classList.add("online-hide");
      }
    };

    ws.onmessage = function (ev) {
      lastReceived = Date.now();
      try {
        var msg = JSON.parse(ev.data);
        if (msg.type === "context") {
          applyContext(msg);
        } else if (msg.type === "button_preset" && msg.preset) {
          applyButtonPreset(msg.preset);
        } else if (msg.type === "spelling_card") {
          renderSpellingCard(!!msg.visible, msg.word || "");
        } else if (msg.type === "control_override") {
          if (msg.profile && findProfile(msg.profile)) {
            setProfile(msg.profile);
          }
          if (msg.mode === "games") {
            gamesOpen = true;
            if (gamesView) gamesView.classList.remove("hidden");
            showMode(isMouseMode);
          } else if (msg.mode === "mouse") {
            gamesOpen = false;
            if (gamesView) gamesView.classList.add("hidden");
            showMode(true);
          } else if (msg.mode === "gamepad") {
            gamesOpen = false;
            if (gamesView) gamesView.classList.add("hidden");
            showMode(false);
          }
        } else if (msg.type === "pong" && msg.ts) {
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
      releaseAllKeys(); resetStick();
      if (wsOpenedAt && Date.now() - wsOpenedAt >= 30000) failedAttempts = 0;
      failedAttempts += 1;
      if (connText) {
        connText.textContent = "Off";
        connText.classList.remove("online-hide");
      }
      clearTimeout(reconnectTimer);
      reconnectTimer = setTimeout(connectWS, Math.min(30000, 1000 * Math.pow(2, Math.min(failedAttempts - 1, 5))));
    };
  }

  setInterval(function () {
    if (!document.hidden && !reconnectTimer && ws && ws.readyState <= 1 &&
        Date.now() - lastReceived > (ws.readyState === 0 ? 30000 : 15000)) {
      ws.close(); // onclose applies the same backoff as network failures.
      return;
    }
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
      if (gamesOpen) {gamesOpen=false; gamesView.classList.add("hidden");}
      releaseAllKeys(); resetStick();
      isMouseMode = !isMouseMode;
      if (gamepadView) gamepadView.classList.toggle("hidden", isMouseMode);
      if (mouseView) mouseView.classList.toggle("hidden", !isMouseMode);
      modeToggle.textContent = isMouseMode ? "🖱️ Windows" : "🎮 Controle";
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
    if (stickBase && stickBase.classList) stickBase.classList.remove("active");
    resetDirState();
  }

  if (stickBase) {
    stickBase.addEventListener("touchstart", function (e) {
      e.preventDefault();
      if (stickTouchId === null && e.changedTouches.length > 0) {
        var t = e.changedTouches[0];
        stickTouchId = t.identifier;
        if (stickBase.classList) stickBase.classList.add("active");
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
    var tapButtonsOpt = opts && opts.tapButtons;
    var twoFingerRightClick = opts && opts.twoFingerRight;
    var doubleTapOnly = !!(opts && opts.doubleTapOnly);
    var rightDragOpt = opts && opts.rightDrag;

    var activeId = null;
    var lastX = 0;
    var lastY = 0;
    var movedPx = 0;
    var dragActive = false;
    var multiTouch = false;
    var tapCount = 0;
    var tapTimer = null;
    var feedbackTimer = null;
    var MULTI_TAP_MS = 260;
    var DRAG_THRESHOLD_PX = 6;
    var accumX = 0;
    var accumY = 0;
    var rafPending = false;

    var raf = window.requestAnimationFrame ||
      function (cb) { return setTimeout(cb, 16); };

    function tapEnabled() {
      if (typeof tapClickOpt === "function") return !!tapClickOpt();
      return !!tapClickOpt;
    }

    function getTapButtons() {
      if (typeof tapButtonsOpt === "function") return tapButtonsOpt() || null;
      if (tapButtonsOpt) return tapButtonsOpt;
      if (tapEnabled()) {
        return { doubleBtn: 1, tripleBtn: 0, singleBtn: doubleTapOnly ? 0 : 1 };
      }
      return null;
    }

    function rightDragEnabled() {
      if (typeof rightDragOpt === "function") return !!rightDragOpt();
      return !!rightDragOpt;
    }

    function clearTapTimer() {
      if (tapTimer) {
        clearTimeout(tapTimer);
        tapTimer = null;
      }
    }

    function showPadFeedback(label) {
      var fb = el.querySelector ? el.querySelector(".pad-feedback") : null;
      if (!fb) return;
      fb.textContent = label;
      fb.classList.remove("hidden");
      fb.classList.add("show");
      if (feedbackTimer) clearTimeout(feedbackTimer);
      feedbackTimer = setTimeout(function () {
        fb.classList.remove("show");
        fb.classList.add("hidden");
        feedbackTimer = null;
      }, 550);
    }

    function flushMove() {
      var dx = accumX;
      var dy = accumY;
      accumX = 0;
      accumY = 0;
      var useRightDrag = rightDragEnabled();
      // Enquanto houver excedente, manda blocos dentro do clamp do backend
      while (Math.abs(dx) >= 1 || Math.abs(dy) >= 1) {
        var sx = Math.round(dx);
        var sy = Math.round(dy);
        if (sx > PROTOCOL_MOUSE_CLAMP) sx = PROTOCOL_MOUSE_CLAMP;
        if (sx < -PROTOCOL_MOUSE_CLAMP) sx = -PROTOCOL_MOUSE_CLAMP;
        if (sy > PROTOCOL_MOUSE_CLAMP) sy = PROTOCOL_MOUSE_CLAMP;
        if (sy < -PROTOCOL_MOUSE_CLAMP) sy = -PROTOCOL_MOUSE_CLAMP;
        if (sx === 0 && sy === 0) break;
        var msg = { type: "mouse_move", dx: sx, dy: sy };
        if (useRightDrag) msg.right_drag = true;
        send(msg);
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

    padResetters.push(function () {
      activeId = null;
      accumX = 0;
      accumY = 0;
      dragActive = false;
      multiTouch = false;
      tapCount = 0;
      clearTapTimer();
    });

    el.addEventListener("touchstart", function (e) {
      e.preventDefault();
      if (activeId === null && e.changedTouches.length > 0) {
        var t = e.changedTouches[0];
        activeId = t.identifier;
        dragActive = false;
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
          var useRightDrag = rightDragEnabled();
          if (useRightDrag) {
            if (!dragActive && movedPx >= DRAG_THRESHOLD_PX) {
              dragActive = true;
              clearTapTimer();
              tapCount = 0;
              send({ type: "camera_drag", active: true });
            }
            if (!dragActive) break;
          }
          var m = mapDelta(rawDx, rawDy);
          var gain = useRightDrag ? cameraGain : 1;
          accumX += m.dx * sensitivity * gain;
          accumY += m.dy * sensitivity * gain;
          if (Math.abs(accumX) >= 1 || Math.abs(accumY) >= 1) scheduleFlush();
          break;
        }
      }
    }, { passive: false });

    function onEnd(e) {
      for (var i = 0; i < e.changedTouches.length; i++) {
        if (e.changedTouches[i].identifier === activeId) {
          activeId = null;
          if (dragActive) {
            flushMove();
            send({ type: "camera_drag", active: false });
            dragActive = false;
            tapCount = 0;
            clearTapTimer();
            multiTouch = false;
            break;
          }
          if (!rightDragEnabled()) {
            flushMove(); // manda o resíduo antes do clique
          } else {
            accumX = 0;
            accumY = 0;
          }
          if (e.type === "touchcancel") {
            multiTouch = false;
            tapCount = 0;
            clearTapTimer();
            break;
          }
          if (multiTouch) {
            if (movedPx < 10 && twoFingerRightClick) {
              click(3);
              showPadFeedback("Clique Dir");
            }
            tapCount = 0;
            clearTapTimer();
          } else if (movedPx < 10) {
            var cfg = getTapButtons();
            if (cfg) {
              if (cfg.singleBtn) {
                click(cfg.singleBtn);
                showPadFeedback(cfg.singleBtn === 3 ? "Clique Dir" : "Clique Esq");
              } else {
                clearTapTimer();
                tapCount += 1;
                if (cfg.tripleBtn && tapCount >= 3) {
                  tapCount = 0;
                  click(cfg.tripleBtn);
                  showPadFeedback(cfg.tripleBtn === 3 ? "Clique Dir" : "Clique Esq");
                } else if (!cfg.tripleBtn && cfg.doubleBtn && tapCount >= 2) {
                  tapCount = 0;
                  click(cfg.doubleBtn);
                  showPadFeedback(cfg.doubleBtn === 3 ? "Clique Dir" : "Clique Esq");
                } else {
                  (function (expectedCfg) {
                    tapTimer = setTimeout(function () {
                      var count = tapCount;
                      tapCount = 0;
                      tapTimer = null;
                      if (count === 2 && expectedCfg.doubleBtn) {
                        click(expectedCfg.doubleBtn);
                        showPadFeedback(expectedCfg.doubleBtn === 3 ? "Clique Dir" : "Clique Esq");
                      }
                    }, MULTI_TAP_MS);
                  })(cfg);
                }
              }
            }
          } else {
            tapCount = 0;
            clearTapTimer();
          }
          multiTouch = false;
          break;
        }
      }
    }
    el.addEventListener("touchend", onEnd, { passive: false });
    el.addEventListener("touchcancel", onEnd, { passive: false });
  }

  // Pad de câmera (lado direito do gamepad):
  // - Perfil Roblox 3D (wasd): arrasta = girar câmera 3D quando o Roblox está aberto
  //   (ou cursor livre automaticamente fora do Roblox / quando alternar 🖱️ Cur),
  //   2 toques = botão esquerdo (sem 3 toques = botão direito para não abrir submenu acidental)
  // - Perfil Poki: cursor livre + duplo toque para clicar esquerdo
  var robloxCameraDrag = safeGetItem("roblox_camera_drag") !== "false";
  var pcInRoblox = true;
  function effectiveCameraDrag() {
    return !!(currentProfile && currentProfile.id === "wasd" && robloxCameraDrag && pcInRoblox);
  }
  bindTrackpad(cameraPad, {
    sensitivity: 1.6,
    tapButtons: function () {
      if (!currentProfile) return null;
      if (currentProfile.id === "wasd") return { doubleBtn: 1, tripleBtn: 0 };
      if (currentProfile.tapToClick) return { doubleBtn: 1, tripleBtn: 0 };
      return null;
    },
    rightDrag: effectiveCameraDrag,
    twoFingerRight: false
  });

  // Touchpad do modo Navegação Windows: cursor livre (sem right_drag),
  // só clica esquerdo com DUPLO TOQUE (2 toques rápidos) ou botões Esq/Dir.
  bindTrackpad(touchPad, {
    sensitivity: 1.4,
    tapButtons: { doubleBtn: 1, tripleBtn: 0 },
    rightDrag: false,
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
  // Preferência fixa no controle do Roblox: troca automática só ativa se o usuário ligar 🤖 Auto
  var autoEnabled = safeGetItem("console_auto") === "true";
  var cameraGain = Number(safeGetItem("console_sensitivity")) || 1;
  if ([1,1.5,2].indexOf(cameraGain) < 0) cameraGain = 1;
  var lastWindow = null;
  var autoBtn = document.getElementById("autoBtn");
  var gamesView = document.getElementById("gamesView");
  var gamesOpen = false;
  var hudMoreBtn = document.getElementById("hudMoreBtn");
  var hudDrawer = document.getElementById("hudDrawer");
  function closeHudDrawer() {
    if (hudDrawer) hudDrawer.classList.add("hidden");
    if (hudMoreBtn) hudMoreBtn.classList.remove("active");
  }
  if (hudMoreBtn && hudDrawer) {
    hudMoreBtn.addEventListener("click", function (e) {
      if (e && e.preventDefault) e.preventDefault();
      if (e && e.stopPropagation) e.stopPropagation();
      var open = hudDrawer.classList.contains("hidden");
      hudDrawer.classList.toggle("hidden", !open);
      hudMoreBtn.classList.toggle("active", open);
    });
    var drawerItems = hudDrawer.querySelectorAll ? hudDrawer.querySelectorAll("button") : [];
    for (var di = 0; di < drawerItems.length; di++) {
      drawerItems[di].addEventListener("click", function () {
        setTimeout(closeHudDrawer, 60);
      });
    }
    document.addEventListener("touchstart", function (e) {
      if (!hudDrawer || hudDrawer.classList.contains("hidden")) return;
      var t = e.target;
      if (t === hudMoreBtn || t === hudDrawer) return;
      if (hudDrawer.contains && hudDrawer.contains(t)) return;
      closeHudDrawer();
    });
  }

  function showMode(mouse) {
    releaseAllKeys(); resetStick(); isMouseMode = mouse;
    gamepadView.classList.toggle("hidden", mouse || gamesOpen);
    mouseView.classList.toggle("hidden", !mouse || gamesOpen);
    modeToggle.textContent = mouse ? "🖱️ Win" : "🎮 Pad";
  }
  function applyContext(msg) {
    pcInRoblox = (msg.app === "roblox");
    renderCamModeBtn();
    var identity = String(msg.window || msg.title) + ":" + msg.app;
    if (identity === lastWindow) return;
    lastWindow = identity;
    if (!autoEnabled) return;
    if (msg.app === "roblox" || msg.app === "emulator") {
      setProfile(msg.app === "roblox" ? "wasd" : "console"); showMode(false);
    } else { showMode(true); }
  }
  autoBtn.classList.toggle("active", autoEnabled);
  autoBtn.addEventListener("click", function () {
    autoEnabled = !autoEnabled; safeSetItem("console_auto", String(autoEnabled));
    autoBtn.classList.toggle("active", autoEnabled);
    if (autoEnabled) {lastWindow=null; connectWS();}
  });
  var gainBtn = document.getElementById("gainBtn");
  gainBtn.textContent = cameraGain + "x";
  gainBtn.addEventListener("click", function () {
    cameraGain = cameraGain === 1 ? 1.5 : cameraGain === 1.5 ? 2 : 1;
    safeSetItem("console_sensitivity", String(cameraGain)); gainBtn.textContent = cameraGain + "x";
  });
  var camModeBtn = document.getElementById("camModeBtn");
  function renderCamModeBtn() {
    if (!camModeBtn) return;
    var active = robloxCameraDrag && pcInRoblox;
    camModeBtn.textContent = active ? "🎥 Câm" : "🖱️ Cur";
    camModeBtn.classList.toggle("active", active);
    if (cameraHint && currentProfile && currentProfile.id === "wasd") {
      cameraHint.textContent = active
        ? "ARRASTE · CÂMERA · 2× CLIQUE"
        : "ARRASTE · CURSOR · 2× CLIQUE";
    }
  }
  if (camModeBtn) {
    renderCamModeBtn();
    camModeBtn.addEventListener("click", function () {
      robloxCameraDrag = !robloxCameraDrag;
      safeSetItem("roblox_camera_drag", String(robloxCameraDrag));
      renderCamModeBtn();
    });
  }
  function api(path, body, callback) {
    var xhr = new XMLHttpRequest();
    xhr.open(body ? "POST" : "GET", path, true);
    xhr.setRequestHeader("Authorization", "Bearer " + token);
    if (body) xhr.setRequestHeader("Content-Type", "application/json");
    xhr.timeout=10000;
    xhr.onload = function () {
      if (xhr.status >= 200 && xhr.status < 300) {
        document.getElementById("launchStatus").textContent = body ? "Comando enviado" : "";
        if (callback) callback(JSON.parse(xhr.responseText));
      } else {document.getElementById("launchStatus").textContent = "Falha: " + xhr.responseText;}
    };
    xhr.onerror = xhr.ontimeout = function () {document.getElementById("launchStatus").textContent = "PC indisponível. Tente novamente.";};
    xhr.send(body ? JSON.stringify(body) : null);
  }
  document.getElementById("gamesBtn").addEventListener("click", function () {
    gamesOpen = !gamesOpen; gamesView.classList.toggle("hidden", !gamesOpen); showMode(isMouseMode);
    if (gamesOpen) api("/api/apps", null, function (apps) {
      var cards = document.getElementById("appCards"); cards.innerHTML = "";
      apps.forEach(function (app) {
        var btn = document.createElement("button"); btn.className="game-card";
        btn.textContent=app.name; btn.disabled=!app.enabled;
        btn.addEventListener("click", function () {api("/api/launch", {id:app.id});}); cards.appendChild(btn);
      });
    });
  });
  var controls = document.querySelectorAll("[data-command]");
  for (var ci=0;ci<controls.length;ci++) (function (btn) {
    btn.addEventListener("click",function () {
      var command=btn.getAttribute("data-command");
      if (command === "fullscreen") send({type:"fullscreen"});
      else if (command === "up" || command === "down") send({type:"mouse_wheel",delta:command === "up" ? 120 : -120});
      else send({type:"combo",name:command});
    });
  })(controls[ci]);
  var systems=document.querySelectorAll("[data-system]");
  for (var si=0;si<systems.length;si++) (function (btn) {
    var armed=false; var timer; var label=btn.textContent;
    btn.addEventListener("click",function () {
      var action=btn.getAttribute("data-system");
      if (action !== "close_app" && !armed) {
        armed=true; btn.textContent="Confirmar " + label + "?";
        timer=setTimeout(function () {armed=false;btn.textContent=label;},4000);return;
      }
      clearTimeout(timer);armed=false;btn.textContent=label;api("/api/system",{action:action});
    });
  })(systems[si]);
  var extraKeyBtns = [
    document.getElementById("extraKey0"),
    document.getElementById("extraKey1"),
    document.getElementById("extraKey2"),
    document.getElementById("extraKey3")
  ];
  var presetCycleBtn = document.getElementById("presetCycleBtn");
  function applyButtonPreset(preset) {
    if (!preset) return;
    releaseAllKeys();
    var wasd = findProfile("wasd");
    if (wasd) {
      if (preset.top_btn && preset.top_btn.key) {
        wasd.buttons.top = {
          key: preset.top_btn.key,
          label: preset.top_btn.label || String(preset.top_btn.key).toUpperCase(),
          sub: preset.top_btn.sub || String(preset.top_btn.key).toUpperCase()
        };
      }
      if (preset.left_btn && preset.left_btn.key) {
        wasd.buttons.left = {
          key: preset.left_btn.key,
          label: preset.left_btn.label || String(preset.left_btn.key).toUpperCase(),
          sub: preset.left_btn.sub || String(preset.left_btn.key).toUpperCase()
        };
      }
      if (preset.right_btn && preset.right_btn.key) {
        wasd.buttons.right = {
          key: preset.right_btn.key,
          label: preset.right_btn.label || String(preset.right_btn.key).toUpperCase(),
          sub: preset.right_btn.sub || String(preset.right_btn.key).toUpperCase()
        };
      }
      if (currentProfile && currentProfile.id === "wasd") {
        renderProfile();
      }
    }
    var extras = preset.extras || [];
    for (var ei = 0; ei < extraKeyBtns.length; ei++) {
      var ebtn = extraKeyBtns[ei];
      if (!ebtn) continue;
      var ecfg = extras[ei];
      if (ecfg && ecfg.key) {
        ebtn.classList.remove("hidden");
        ebtn.setAttribute("data-key", ecfg.key);
        setButtonContent(ebtn, ecfg.label || String(ecfg.key).toUpperCase(), ecfg.sub || String(ecfg.key).toUpperCase());
      } else {
        ebtn.classList.add("hidden");
        if (ebtn.removeAttribute) ebtn.removeAttribute("data-key");
      }
    }
    if (presetCycleBtn && preset.name) {
      presetCycleBtn.textContent = "⚡ " + preset.name;
    }
  }
  if (presetCycleBtn) {
    presetCycleBtn.addEventListener("click", function (e) {
      if (e && e.preventDefault) e.preventDefault();
      send({ type: "set_button_preset", preset_id: "cycle" });
    });
  }

  var spellingCard = document.getElementById("spellingCard");
  var spellingWordEl = document.getElementById("spellingWord");
  var spellingCloseBtn = document.getElementById("spellingCloseBtn");
  function renderSpellingCard(visible, word) {
    if (!spellingCard || !spellingWordEl) return;
    if (visible && word) {
      spellingWordEl.textContent = String(word).toUpperCase();
      spellingCard.classList.remove("hidden");
    } else {
      spellingCard.classList.add("hidden");
      spellingWordEl.textContent = "";
    }
  }
  if (spellingCloseBtn) {
    function closeSpellingNow(e) {
      if (e && e.preventDefault) e.preventDefault();
      if (e && e.stopPropagation) e.stopPropagation();
      renderSpellingCard(false, "");
      send({ type: "close_spelling_card" });
    }
    spellingCloseBtn.addEventListener("touchend", closeSpellingNow, { passive: false });
    spellingCloseBtn.addEventListener("click", closeSpellingNow);
  }

  // Teclado virtual horizontal estilo console (digitação ao vivo letra por letra)
  var quickKbdBtn = document.getElementById("quickKbdBtn");
  var virtualKbd = document.getElementById("virtualKbd");
  var vkbdCloseBtn = document.getElementById("vkbdCloseBtn");
  function setVirtualKbdOpen(open) {
    if (!virtualKbd) return;
    virtualKbd.classList.toggle("hidden", !open);
    if (appRoot) appRoot.classList.toggle("kbd-open", open);
    if (open) resetStick();
    if (spellingCard) spellingCard.classList.toggle("with-kbd", open);
    if (quickKbdBtn) quickKbdBtn.classList.toggle("active", open);
  }
  if (quickKbdBtn) {
    quickKbdBtn.addEventListener("click", function (e) {
      if (e && e.preventDefault) e.preventDefault();
      var isHidden = virtualKbd && virtualKbd.classList.contains("hidden");
      setVirtualKbdOpen(!!isHidden);
    });
  }
  if (vkbdCloseBtn) {
    function closeVkbd(e) {
      if (e && e.preventDefault) e.preventDefault();
      if (e && e.stopPropagation) e.stopPropagation();
      setVirtualKbdOpen(false);
    }
    vkbdCloseBtn.addEventListener("touchend", closeVkbd, { passive: false });
    vkbdCloseBtn.addEventListener("click", closeVkbd);
  }
  var vkKeys = document.querySelectorAll(".vk-key");
  for (var vki = 0; vki < vkKeys.length; vki++) {
    (function (btn) {
      var repeatDelay = null;
      var repeatInterval = null;
      var lastTouchTs = 0;

      function stopRepeat() {
        if (repeatDelay) { clearTimeout(repeatDelay); repeatDelay = null; }
        if (repeatInterval) { clearInterval(repeatInterval); repeatInterval = null; }
        btn.classList.remove("pressed");
      }

      function emitKey() {
        var ch = btn.getAttribute("data-vchar");
        var act = btn.getAttribute("data-vact");
        if (ch !== null && ch !== "") {
          send({ type: "text", text: ch });
        } else if (act) {
          send({ type: "key", key: act, pressed: true });
          setTimeout(function () {
            send({ type: "key", key: act, pressed: false });
          }, 35);
        }
      }

      function onDown(e, isTouch) {
        if (e && e.preventDefault) e.preventDefault();
        if (isTouch) {
          lastTouchTs = Date.now();
        } else if (Date.now() - lastTouchTs < 500) {
          return;
        }
        btn.classList.add("pressed");
        emitKey();
        if (btn.getAttribute("data-vact") === "BackSpace") {
          stopRepeat();
          btn.classList.add("pressed");
          repeatDelay = setTimeout(function () {
            repeatInterval = setInterval(emitKey, 100);
          }, 380);
        }
      }

      btn.addEventListener("touchstart", function (e) { onDown(e, true); }, { passive: false });
      btn.addEventListener("touchend", function (e) { if (e && e.preventDefault) e.preventDefault(); stopRepeat(); }, { passive: false });
      btn.addEventListener("touchcancel", stopRepeat, { passive: false });
      btn.addEventListener("mousedown", function (e) { onDown(e, false); });
      btn.addEventListener("mouseup", stopRepeat);
      btn.addEventListener("mouseleave", stopRepeat);
    })(vkKeys[vki]);
  }
  // -------------------------------------------------------------------
  // Orb Flutuante Arrastável — Conversa Contínua em Streaming (iOS 15)
  // Usa Web Audio API (PCM 16kHz WAV + VAD) em vez de MediaRecorder
  // para 100% de compatibilidade com Safari iOS 15 no iPhone 6s.
  // -------------------------------------------------------------------
  var voiceOrb = document.getElementById("voiceOrb");
  var orbCore = voiceOrb ? voiceOrb.querySelector(".orb-core") : null;
  var voiceToast = document.getElementById("voiceToast");
  var voiceToastTimer = null;

  var VOICE_AUTOSTART_KEY = "game_jota_voice_autostart";
  var voiceStreamActive = false;
  var voiceStandby = false;
  var voicePaused = false;
  var voiceAutoPending = false;
  var voiceResumeTimer = null;
  var audioCtx = null;
  var audioStream = null;
  var audioSource = null;
  var audioProcessor = null;
  var audioZeroGain = null;

  var vadPreRoll = [];
  var vadChunks = [];
  var vadSpeaking = false;
  var vadSpeechStart = 0;
  var vadLastVoice = 0;
  var VAD_THRESHOLD = 0.020;
  var VAD_SILENCE_MS = 1050;
  var VAD_MIN_SPEECH_MS = 320;
  var VAD_MAX_SPEECH_MS = 10000;

  function setOrbState(state) {
    if (!voiceOrb) return;
    voiceOrb.classList.remove("listening", "hearing", "thinking", "speaking", "sleeping");
    if (state && state !== "idle") voiceOrb.classList.add(state);
    if (orbCore && state !== "listening" && state !== "hearing") {
      orbCore.style.transform = "";
    }
  }

  function showVoiceToast(text, durationMs) {
    if (!voiceToast) return;
    voiceToast.textContent = text;
    voiceToast.classList.remove("hidden");
    clearTimeout(voiceToastTimer);
    if (durationMs && durationMs > 0) {
      voiceToastTimer = setTimeout(function () {
        voiceToast.classList.add("hidden");
      }, durationMs);
    }
  }

  function hideVoiceToast() {
    clearTimeout(voiceToastTimer);
    if (voiceToast) voiceToast.classList.add("hidden");
  }

  function encodeWav16k(chunks, srcRate) {
    var totalLen = 0;
    for (var i = 0; i < chunks.length; i++) totalLen += chunks[i].length;
    var merged = new Float32Array(totalLen);
    var offset = 0;
    for (var j = 0; j < chunks.length; j++) {
      merged.set(chunks[j], offset);
      offset += chunks[j].length;
    }
    var targetRate = 16000;
    var ratio = srcRate / targetRate;
    var outLen = Math.max(1, Math.floor(totalLen / ratio));
    var buffer = new ArrayBuffer(44 + outLen * 2);
    var view = new DataView(buffer);

    function writeStr(pos, s) {
      for (var k = 0; k < s.length; k++) view.setUint8(pos + k, s.charCodeAt(k));
    }
    writeStr(0, "RIFF");
    view.setUint32(4, 36 + outLen * 2, true);
    writeStr(8, "WAVE");
    writeStr(12, "fmt ");
    view.setUint32(16, 16, true);
    view.setUint16(20, 1, true); // PCM
    view.setUint16(22, 1, true); // mono
    view.setUint32(24, targetRate, true);
    view.setUint32(28, targetRate * 2, true);
    view.setUint16(32, 2, true);
    view.setUint16(34, 16, true);
    writeStr(36, "data");
    view.setUint32(40, outLen * 2, true);

    var idx = 44;
    for (var n = 0; n < outLen; n++) {
      var start = Math.floor(n * ratio);
      var end = Math.min(totalLen, Math.floor((n + 1) * ratio));
      var sum = 0;
      var cnt = 0;
      for (var m = start; m < end; m++) {
        sum += merged[m];
        cnt++;
      }
      var sample = cnt > 0 ? (sum / cnt) : merged[start];
      if (sample > 1) sample = 1;
      if (sample < -1) sample = -1;
      view.setInt16(idx, sample < 0 ? sample * 0x8000 : sample * 0x7FFF, true);
      idx += 2;
    }
    return new Blob([buffer], { type: "audio/wav" });
  }

  function resumeListening() {
    clearTimeout(voiceResumeTimer);
    voicePaused = false;
    vadPreRoll = [];
    vadChunks = [];
    vadSpeaking = false;
    setOrbState(!voiceStreamActive ? "idle" : voiceStandby ? "sleeping" : "listening");
  }

  function resumeListeningAfter(ms) {
    clearTimeout(voiceResumeTimer);
    voiceResumeTimer = setTimeout(function () {
      if (voiceStreamActive) resumeListening();
    }, ms);
  }

  function sendVoiceText(text) {
    if (!text) return;
    voicePaused = true;
    setOrbState("thinking");
    showVoiceToast("Íris pensando...", 15000);
    var xhr = new XMLHttpRequest();
    xhr.open("POST", "/api/voice/text", true);
    xhr.setRequestHeader("Authorization", "Bearer " + token);
    xhr.setRequestHeader("Content-Type", "application/json");
    xhr.timeout = 25000;
    xhr.onload = function () {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          var res = JSON.parse(xhr.responseText);
          if (res.provider === "ignored" || !res.reply) {
            hideVoiceToast();
            resumeListening();
            return;
          }
          setOrbState("speaking");
          showVoiceToast(res.reply, 4500);
          var waitMs = (res.duration_ms || 1500) + 450;
          if (voiceStreamActive) resumeListeningAfter(waitMs);
          else setTimeout(function () { setOrbState("idle"); voicePaused = false; }, waitMs);
          return;
        } catch (e) {}
      }
      voicePaused = false;
      setOrbState(voiceStreamActive ? "listening" : "idle");
      showVoiceToast("Erro na voz: " + (xhr.responseText || xhr.status), 4000);
    };
    xhr.onerror = xhr.ontimeout = function () {
      voicePaused = false;
      setOrbState(voiceStreamActive ? "listening" : "idle");
      showVoiceToast("Sem resposta da Íris no PC.", 3500);
    };
    xhr.send(JSON.stringify({ text: text, speak: true }));
  }

  function sendVoiceWav(blob) {
    if (!blob || !blob.size) {
      resumeListeningAfter(200);
      return;
    }
    voicePaused = true;
    hideVoiceToast();
    if (!voiceStandby) setOrbState("thinking");
    var url = voiceStandby ? "/api/voice?standby=1" : "/api/voice";
    var xhr = new XMLHttpRequest();
    xhr.open("POST", url, true);
    xhr.setRequestHeader("Authorization", "Bearer " + token);
    xhr.setRequestHeader("Content-Type", "audio/wav");
    xhr.timeout = 30000;
    xhr.onload = function () {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          var res = JSON.parse(xhr.responseText);
          if (res.voice_mode === "sleep") voiceStandby = true;
          else if (res.voice_mode === "wake") voiceStandby = false;
          if (res.provider === "ignored" || !res.reply) {
            hideVoiceToast();
            resumeListening();
            return;
          }
          if (res.voice_mode === "stop") {
            safeSetItem(VOICE_AUTOSTART_KEY, "0");
            setOrbState("speaking");
            showVoiceToast(res.reply, 3000);
            setTimeout(function () { stopVoiceStream(true); }, (res.duration_ms || 1200) + 300);
            return;
          }
          setOrbState("speaking");
          if (res.voice_mode === "sleep") showVoiceToast("💤 " + res.reply, 4000);
          else showVoiceToast("\"" + res.transcript + "\" → " + res.reply, 5000);
          resumeListeningAfter((res.duration_ms || 1600) + 450);
          return;
        } catch (e) {}
      }
      if (!voiceStandby) showVoiceToast("Erro na voz: " + (xhr.responseText || xhr.status), 3500);
      resumeListeningAfter(800);
    };
    xhr.onerror = xhr.ontimeout = function () {
      if (!voiceStandby) showVoiceToast("Falha ao enviar áudio.", 3000);
      resumeListeningAfter(1000);
    };
    xhr.send(blob);
  }

  var syncOrbBounds = null;
  function stopVoiceStream(silent) {
    voiceStreamActive = false;
    voiceStandby = false;
    voicePaused = false;
    vadSpeaking = false;
    vadPreRoll = [];
    vadChunks = [];
    if (appRoot) appRoot.classList.remove("mic-active");
    if (syncOrbBounds) syncOrbBounds();
    clearTimeout(voiceResumeTimer);
    try { if (audioProcessor) audioProcessor.disconnect(); } catch (e) {}
    try { if (audioSource) audioSource.disconnect(); } catch (e) {}
    try { if (audioZeroGain) audioZeroGain.disconnect(); } catch (e) {}
    try {
      if (audioStream) audioStream.getTracks().forEach(function (t) { t.stop(); });
    } catch (e) {}
    try { if (audioCtx && audioCtx.close) audioCtx.close(); } catch (e) {}
    audioProcessor = null;
    audioSource = null;
    audioZeroGain = null;
    audioStream = null;
    audioCtx = null;
    setOrbState("idle");
    if (!silent) showVoiceToast("Íris em espera", 1800);
  }

  function startVoiceStream() {
    var AudioCtx = window.AudioContext || window.webkitAudioContext;
    var canMic = !!(navigator.mediaDevices && navigator.mediaDevices.getUserMedia && AudioCtx);
    if (!canMic) {
      var typed = window.prompt(
        "Fale pelo microfone do teclado ou digite para a Íris (para conversa contínua no Orb, abra https://" + window.location.hostname + ":8788/):"
      );
      if (typed && typed.replace(/\s+/g, "")) sendVoiceText(typed);
      return;
    }

    voiceStreamActive = true;
    voicePaused = false;
    vadSpeaking = false;
    vadPreRoll = [];
    vadChunks = [];
    setOrbState("listening");
    showVoiceToast("Íris ouvindo... pode falar!", 2500);

    try {
      audioCtx = new AudioCtx();
      if (audioCtx.state === "suspended" && audioCtx.resume) audioCtx.resume();
    } catch (e) {
      stopVoiceStream(true);
      showVoiceToast("Áudio indisponível neste navegador.", 3500);
      return;
    }

    navigator.mediaDevices.getUserMedia({
      audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true }
    }).then(function (stream) {
      if (!voiceStreamActive) {
        try { stream.getTracks().forEach(function (t) { t.stop(); }); } catch (e) {}
        return;
      }
      safeSetItem(VOICE_AUTOSTART_KEY, "1");
      voiceAutoPending = false;
      if (appRoot) appRoot.classList.add("mic-active");
      if (syncOrbBounds) syncOrbBounds();
      audioStream = stream;
      audioSource = audioCtx.createMediaStreamSource(stream);
      audioProcessor = audioCtx.createScriptProcessor(4096, 1, 1);
      audioZeroGain = audioCtx.createGain();
      audioZeroGain.gain.value = 0;

      // Pool fixo de 4 buffers para pré-roll: evita alocar Float32Array 11x/s em silêncio (alivia GC/RAM no iPhone 6s)
      var preRollPool = [
        new Float32Array(4096),
        new Float32Array(4096),
        new Float32Array(4096),
        new Float32Array(4096)
      ];
      var preRollCount = 0;
      var preRollWriteIdx = 0;
      var lastOrbScale = 1;

      audioProcessor.onaudioprocess = function (ev) {
        if (!voiceStreamActive || voicePaused) return;
        var input = ev.inputBuffer.getChannelData(0);
        var len = input.length;
        var sumSq = 0;
        for (var i = 0; i < len; i++) {
          var v = input[i];
          sumSq += v * v;
        }
        var rms = Math.sqrt(sumSq / len);
        var now = Date.now();

        if (orbCore) {
          var scale = 1 + Math.min(0.45, rms * 8);
          if (Math.abs(scale - lastOrbScale) >= 0.04 || (scale === 1 && lastOrbScale !== 1)) {
            lastOrbScale = scale;
            orbCore.style.transform = scale <= 1.01 ? "" : "scale(" + scale.toFixed(2) + ")";
          }
        }

        if (rms >= VAD_THRESHOLD) {
          if (!vadSpeaking) {
            vadSpeaking = true;
            vadSpeechStart = now;
            vadChunks = [];
            var startIdx = preRollCount < 4 ? 0 : preRollWriteIdx;
            for (var p = 0; p < preRollCount; p++) {
              var slot = preRollPool[(startIdx + p) % 4];
              var cloned = new Float32Array(slot.length);
              cloned.set(slot);
              vadChunks.push(cloned);
            }
            preRollCount = 0;
            preRollWriteIdx = 0;
            if (!voiceStandby) setOrbState("hearing");
          }
          vadLastVoice = now;
          var activeCopy = new Float32Array(len);
          activeCopy.set(input);
          vadChunks.push(activeCopy);
        } else if (vadSpeaking) {
          var tailCopy = new Float32Array(len);
          tailCopy.set(input);
          vadChunks.push(tailCopy);
          var silenceElapsed = now - vadLastVoice;
          var speechElapsed = now - vadSpeechStart;
          if (silenceElapsed >= VAD_SILENCE_MS || speechElapsed >= VAD_MAX_SPEECH_MS) {
            var chunksToSend = vadChunks;
            var durSpeech = vadLastVoice - vadSpeechStart;
            vadSpeaking = false;
            vadChunks = [];
            preRollCount = 0;
            preRollWriteIdx = 0;
            if (durSpeech >= VAD_MIN_SPEECH_MS) {
              var wav = encodeWav16k(chunksToSend, audioCtx.sampleRate || 44100);
              sendVoiceWav(wav);
            } else {
              setOrbState(voiceStandby ? "sleeping" : "listening");
            }
          }
        } else {
          var poolSlot = preRollPool[preRollWriteIdx];
          if (!poolSlot || poolSlot.length !== len) {
            poolSlot = new Float32Array(len);
            preRollPool[preRollWriteIdx] = poolSlot;
          }
          poolSlot.set(input);
          preRollWriteIdx = (preRollWriteIdx + 1) % 4;
          if (preRollCount < 4) preRollCount += 1;
        }
      };

      audioSource.connect(audioProcessor);
      audioProcessor.connect(audioZeroGain);
      audioZeroGain.connect(audioCtx.destination);
    }, function () {
      stopVoiceStream(true);
      showVoiceToast("Permita o microfone em https://" + window.location.hostname + ":8788/", 5000);
    });
  }

  // Arrastar Orb livremente em 60 FPS (position: fixed na viewport + posição relativa 0..1)
  if (voiceOrb) {
    (function () {
      var ORB_POS_KEY = "game_jota_orb_ratio_v2";
      var orbSize = 54;
      var orbX = 0;
      var orbY = 0;
      var ratioX = 0.88;
      var ratioY = 0.78;

      function getBounds() {
        var w = window.innerWidth || document.documentElement.clientWidth || 667;
        var h = window.innerHeight || document.documentElement.clientHeight || 375;
        return {
          maxX: Math.max(8, w - orbSize - 8),
          maxY: Math.max(8, h - orbSize - 8)
        };
      }

      function applyOrbPos(x, y) {
        var b = getBounds();
        var minY = voiceStreamActive ? 46 : 10;
        var minX = 10;
        if (x < minX) x = minX;
        if (x > b.maxX) x = b.maxX;
        if (y < minY) y = minY;
        if (y > b.maxY) y = b.maxY;
        orbX = Math.round(x);
        orbY = Math.round(y);
        ratioX = b.maxX > minX ? (orbX - minX) / (b.maxX - minX) : 0.5;
        ratioY = b.maxY > minY ? (orbY - minY) / (b.maxY - minY) : 0.5;
        voiceOrb.style.transform = "translate3d(" + orbX + "px," + orbY + "px,0)";
      }

      function applyFromRatio() {
        var b = getBounds();
        var minY = voiceStreamActive ? 46 : 10;
        var minX = 10;
        applyOrbPos(minX + ratioX * (b.maxX - minX), minY + ratioY * (b.maxY - minY));
      }
      syncOrbBounds = applyFromRatio;

      try {
        var saved = safeGetItem(ORB_POS_KEY);
        if (saved) {
          var p = JSON.parse(saved);
          if (typeof p.rx === "number" && typeof p.ry === "number" && p.rx >= 0 && p.rx <= 1 && p.ry >= 0 && p.ry <= 1) {
            ratioX = p.rx;
            ratioY = p.ry;
          }
        }
      } catch (e) {}
      applyFromRatio();

      window.addEventListener("resize", applyFromRatio);
      window.addEventListener("orientationchange", function () {
        setTimeout(applyFromRatio, 180);
      });

      var dragId = null;
      var startX = 0;
      var startY = 0;
      var origX = 0;
      var origY = 0;
      var dragged = false;

      function startOrb(cx, cy, id) {
        dragId = id;
        startX = cx;
        startY = cy;
        origX = orbX;
        origY = orbY;
        dragged = false;
      }

      function moveOrb(cx, cy) {
        var dx = cx - startX;
        var dy = cy - startY;
        if (!dragged && (Math.abs(dx) + Math.abs(dy) > 8)) {
          dragged = true;
        }
        if (dragged) applyOrbPos(origX + dx, origY + dy);
      }

      function endOrb() {
        dragId = null;
        if (dragged) {
          safeSetItem(ORB_POS_KEY, JSON.stringify({ rx: Number(ratioX.toFixed(3)), ry: Number(ratioY.toFixed(3)) }));
        } else {
          if (voiceStreamActive) {
            safeSetItem(VOICE_AUTOSTART_KEY, "0");
            voiceAutoPending = false;
            stopVoiceStream(false);
          } else {
            startVoiceStream();
          }
        }
      }

      voiceOrb.addEventListener("touchstart", function (e) {
        e.preventDefault();
        e.stopPropagation();
        if (dragId === null && e.changedTouches.length > 0) {
          var t = e.changedTouches[0];
          startOrb(t.clientX, t.clientY, t.identifier);
        }
      }, { passive: false });

      voiceOrb.addEventListener("touchmove", function (e) {
        e.preventDefault();
        e.stopPropagation();
        for (var i = 0; i < e.changedTouches.length; i++) {
          var t = e.changedTouches[i];
          if (t.identifier === dragId) {
            moveOrb(t.clientX, t.clientY);
            break;
          }
        }
      }, { passive: false });

      function onTouchEnd(e) {
        e.stopPropagation();
        for (var i = 0; i < e.changedTouches.length; i++) {
          if (e.changedTouches[i].identifier === dragId) {
            endOrb();
            break;
          }
        }
      }
      voiceOrb.addEventListener("touchend", onTouchEnd, { passive: false });
      voiceOrb.addEventListener("touchcancel", onTouchEnd, { passive: false });

      voiceOrb.addEventListener("mousedown", function (e) {
        e.preventDefault();
        e.stopPropagation();
        startOrb(e.clientX, e.clientY, "mouse");
        function mm(ev) { if (dragId === "mouse") moveOrb(ev.clientX, ev.clientY); }
        function mu() {
          window.removeEventListener("mousemove", mm);
          window.removeEventListener("mouseup", mu);
          if (dragId === "mouse") endOrb();
        }
        window.addEventListener("mousemove", mm);
        window.addEventListener("mouseup", mu);
      });
    })();
  }

  // Auto-start da Íris se o microfone já foi autorizado antes
  if (safeGetItem(VOICE_AUTOSTART_KEY) === "1") {
    var AudioCtxCheck = window.AudioContext || window.webkitAudioContext;
    if (navigator.mediaDevices && navigator.mediaDevices.getUserMedia && AudioCtxCheck) {
      voiceAutoPending = true;
      function tryAutoStartVoice() {
        if (!voiceAutoPending || voiceStreamActive) return;
        voiceAutoPending = false;
        startVoiceStream();
      }
      // Tenta ligar logo após conectar; se o Safari exigir 1º gesto, liga no 1º toque na tela
      setTimeout(function () {
        if (voiceAutoPending && !voiceStreamActive && !document.hidden) {
          tryAutoStartVoice();
        }
      }, 900);
      function wakeAudioOnFirstGesture() {
        if (audioCtx && audioCtx.state === "suspended" && audioCtx.resume) {
          try { audioCtx.resume(); } catch (e) {}
        }
        if (voiceAutoPending && !voiceStreamActive) {
          tryAutoStartVoice();
        }
      }
      document.addEventListener("touchstart", wakeAudioOnFirstGesture, { passive: true });
      document.addEventListener("mousedown", wakeAudioOnFirstGesture, { passive: true });
    }
  }

  function resumeConnection() {
    if (!document.hidden && (!ws || ws.readyState !== 1 || Date.now() - lastReceived > 4000)) connectWS();
  }
  document.addEventListener("visibilitychange",function () {
    if (document.hidden) {releaseAllKeys();resetStick();} else {resumeConnection();}
  });
  window.addEventListener("pageshow",resumeConnection);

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
