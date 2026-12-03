(function () {
  "use strict";

  function getParam(name) {
    var m = new RegExp("[?&]" + name + "=([^&]+)").exec(window.location.search);
    return m ? decodeURIComponent(m[1]) : "";
  }

  var TOKEN_STORAGE_KEY = "game_jota_active_token";
  var urlToken = getParam("token");
  var token = urlToken || "";
  if (token) {
    try { localStorage.setItem(TOKEN_STORAGE_KEY, token); } catch (e) {}
  } else {
    try { token = localStorage.getItem(TOKEN_STORAGE_KEY) || ""; } catch (e) {}
  }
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
  var stopBtn = document.getElementById("stopBtn");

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

  // Hard block pull-to-refresh / rubber-band scrolling on iOS 15 Safari
  document.addEventListener("touchmove", function (e) {
    if (e.target && (e.target.id === "textInput" || e.target.id === "manualTokenInput")) return;
    e.preventDefault();
  }, { passive: false });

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
    // Extract token if user pasted full URL from QR Code
    var m = /[?&]token=([^&]+)/.exec(newToken);
    token = m ? decodeURIComponent(m[1]) : newToken.trim();
    try { localStorage.setItem(TOKEN_STORAGE_KEY, token); } catch (e) {}
    hidePairModal();
    if (ws) {
      try { ws.close(); } catch (e) {}
    }
    connectWS();
  }

  function clearSavedToken() {
    token = "";
    try { localStorage.removeItem(TOKEN_STORAGE_KEY); } catch (e) {}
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

  // Hide Install button if already running as installed standalone PWA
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
      // Strip ?token=... from address bar so iOS Add-to-Home-Screen saves clean /controller URL!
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
    // Require landscape (physical OR CSS-rotated) before unlocking the controller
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

  // Rotate 90deg toggle (works even with iOS Rotation Lock ON)
  function toggleRotate() {
    isRotated = !isRotated;
    appRoot.classList.toggle("rotated", isRotated);
    if (rotateBtn) rotateBtn.classList.toggle("active", isRotated);
    checkOrientationGate();
  }
  if (rotateBtn) {
    rotateBtn.addEventListener("click", toggleRotate);
  }
  if (forceRotateBtn) {
    forceRotateBtn.addEventListener("click", function () {
      if (!isRotated) toggleRotate();
    });
  }

  function mapDelta(rawDx, rawDy) {
    // When CSS-rotated 90deg clockwise, screen +Y maps to local +X and screen -X maps to local +Y
    if (!isRotated) return { dx: rawDx, dy: rawDy };
    return { dx: rawDy, dy: -rawDx };
  }

  function fmtTime(sec) {
    var m = Math.floor(sec / 60);
    var s = sec % 60;
    return (m < 10 ? "0" : "") + m + ":" + (s < 10 ? "0" : "") + s;
  }

  function send(obj) {
    if (ws && ws.readyState === 1) {
      ws.send(JSON.stringify(obj));
    }
  }

  if (openQrBtn) {
    openQrBtn.addEventListener("click", function () {
      clearSavedToken();
      if (ws) { try { ws.close(); } catch (e) {} }
      showPairModal("Escaneie o novo QR Code exibido na TV:");
    });
  }

  function connectWS() {
    var proto = window.location.protocol === "https:" ? "wss://" : "ws://";
    var url = proto + window.location.host + "/ws/controller?token=" + encodeURIComponent(token);
    wsEverOpened = false;
    ws = new WebSocket(url);

    ws.onopen = function () {
      wsEverOpened = true;
      failedAttempts = 0;
      connDot.className = "dot online";
      connText.textContent = "Conectado";
    };

    ws.onmessage = function (ev) {
      try {
        var msg = JSON.parse(ev.data);
        if (msg.type === "pong" && msg.ts) {
          var rtt = Date.now() - msg.ts;
          rttText.textContent = rtt + " ms";
          if (typeof msg.elapsed_sec === "number") {
            sessionInfo.textContent = fmtTime(msg.elapsed_sec) + " · $" + Number(msg.estimated_cost_usd || 0).toFixed(3);
          }
          updateGameButton(msg.stage, msg.stream_url);
        } else if (msg.type === "hello" && msg.status) {
          sessionInfo.textContent = fmtTime(msg.status.elapsed_sec || 0) + " · $" + Number(msg.status.estimated_cost_usd || 0).toFixed(3);
          updateGameButton(msg.status.stage, msg.status.stream_url);
        } else if (msg.type === "status" && msg.status && msg.status.stage === "IDLE") {
          clearSavedToken();
          updateGameButton("IDLE", null);
          stopBtn.textContent = "Encerrar";
          if (ws) { try { ws.close(); } catch (e) {} }
          connDot.className = "dot offline";
          connText.textContent = "Sessão encerrada";
          showPairModal("GPU encerrada com sucesso! Leia o novo QR Code ou vincule novamente:");
        }
      } catch (e) {}
    };

    ws.onclose = function (ev) {
      connDot.className = "dot offline";
      if (!wsEverOpened) {
        failedAttempts += 1;
      }
      if (!token || ev.code === 4401 || failedAttempts >= 2) {
        failedAttempts = 0;
        clearSavedToken();
        connText.textContent = "Não pareado";
        showPairModal("Sessão encerrada ou expirada. Leia o novo QR Code para vincular:");
      } else {
        connText.textContent = "Reconectando...";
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

  if (openGameBtn) {
    openGameBtn.addEventListener("click", function () {
      send({ type: "open_game" });
      if (currentStreamUrl) {
        window.open(currentStreamUrl, "_blank");
      }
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

  // Mode toggle
  modeToggle.addEventListener("click", function () {
    isMouseMode = !isMouseMode;
    gamepadView.classList.toggle("hidden", isMouseMode);
    mouseView.classList.toggle("hidden", !isMouseMode);
    modeToggle.textContent = isMouseMode ? "🖱️ Mouse" : "🎮 Gamepad";
  });

  // Two-tap safe GPU destroy button
  stopBtn.addEventListener("click", function () {
    if (!stopConfirm) {
      stopConfirm = true;
      stopBtn.classList.add("confirm");
      stopBtn.textContent = "Confirmar Destruir?";
      clearTimeout(stopConfirmTimer);
      stopConfirmTimer = setTimeout(function () {
        stopConfirm = false;
        stopBtn.classList.remove("confirm");
        stopBtn.textContent = "Encerrar GPU";
      }, 4000);
      return;
    }
    stopConfirm = false;
    stopBtn.classList.remove("confirm");
    stopBtn.textContent = "Destruindo...";
    send({ type: "stop_session" });
  });

  // Left virtual analog stick -> WASD (multi-touch safe for iOS 15 Safari)
  var stickBase = document.getElementById("stickBase");
  var stickKnob = document.getElementById("stickKnob");
  var stickTouchId = null;
  var stickRadius = 52;
  var keyState = { w: false, a: false, s: false, d: false };

  function setDirKey(k, pressed) {
    if (keyState[k] !== pressed) {
      keyState[k] = pressed;
      send({ type: "key", key: k, pressed: pressed });
    }
  }

  function updateStick(clientX, clientY) {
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
    stickKnob.style.transform = "translate3d(" + dx + "px," + dy + "px,0)";
    var dead = 14;
    setDirKey("w", dy < -dead);
    setDirKey("s", dy > dead);
    setDirKey("a", dx < -dead);
    setDirKey("d", dx > dead);
  }

  function resetStick() {
    stickTouchId = null;
    stickKnob.style.transform = "translate3d(0,0,0)";
    setDirKey("w", false);
    setDirKey("a", false);
    setDirKey("s", false);
    setDirKey("d", false);
  }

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

  // Camera & Touchpad relative mouse movement
  function bindTrackpad(el, sensitivity, tapToClick) {
    var activeId = null;
    var lastX = 0;
    var lastY = 0;
    var moved = false;

    el.addEventListener("touchstart", function (e) {
      e.preventDefault();
      if (activeId === null && e.changedTouches.length > 0) {
        var t = e.changedTouches[0];
        activeId = t.identifier;
        lastX = t.clientX;
        lastY = t.clientY;
        moved = false;
      }
    }, { passive: false });

    el.addEventListener("touchmove", function (e) {
      e.preventDefault();
      for (var i = 0; i < e.changedTouches.length; i++) {
        var t = e.changedTouches[i];
        if (t.identifier === activeId) {
          var m = mapDelta(t.clientX - lastX, t.clientY - lastY);
          var dx = m.dx * sensitivity;
          var dy = m.dy * sensitivity;
          lastX = t.clientX;
          lastY = t.clientY;
          if (Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5) {
            moved = true;
            send({ type: "mouse_move", dx: dx, dy: dy });
          }
          break;
        }
      }
    }, { passive: false });

    function onEnd(e) {
      for (var i = 0; i < e.changedTouches.length; i++) {
        if (e.changedTouches[i].identifier === activeId) {
          if (tapToClick && !moved) {
            send({ type: "mouse_btn", button: "1", pressed: true });
            setTimeout(function () {
              send({ type: "mouse_btn", button: "1", pressed: false });
            }, 40);
          }
          activeId = null;
          break;
        }
      }
    }
    el.addEventListener("touchend", onEnd, { passive: false });
    el.addEventListener("touchcancel", onEnd, { passive: false });
  }

  bindTrackpad(document.getElementById("cameraPad"), 1.6, false);
  bindTrackpad(document.getElementById("touchPad"), 1.4, true);

  // Action buttons (touch + mouse fallback)
  var keyBtns = document.querySelectorAll("[data-key]");
  for (var i = 0; i < keyBtns.length; i++) {
    (function (btn) {
      var key = btn.getAttribute("data-key");
      function down(e) {
        e.preventDefault();
        btn.classList.add("pressed");
        send({ type: "key", key: key, pressed: true });
      }
      function up(e) {
        e.preventDefault();
        btn.classList.remove("pressed");
        send({ type: "key", key: key, pressed: false });
      }
      btn.addEventListener("touchstart", down, { passive: false });
      btn.addEventListener("touchend", up, { passive: false });
      btn.addEventListener("touchcancel", up, { passive: false });
      btn.addEventListener("mousedown", down);
      btn.addEventListener("mouseup", up);
    })(keyBtns[i]);
  }

  // Mouse click buttons
  function bindMouseBtn(id, buttonNum) {
    var btn = document.getElementById(id);
    function down(e) {
      e.preventDefault();
      send({ type: "mouse_btn", button: buttonNum, pressed: true });
    }
    function up(e) {
      e.preventDefault();
      send({ type: "mouse_btn", button: buttonNum, pressed: false });
    }
    btn.addEventListener("touchstart", down, { passive: false });
    btn.addEventListener("touchend", up, { passive: false });
    btn.addEventListener("mousedown", down);
    btn.addEventListener("mouseup", up);
  }
  bindMouseBtn("leftClick", "1");
  bindMouseBtn("rightClick", "3");

  // Native iPhone keyboard text input
  var textForm = document.getElementById("textForm");
  var textInput = document.getElementById("textInput");
  textForm.addEventListener("submit", function (e) {
    e.preventDefault();
    var val = textInput.value;
    if (val) {
      send({ type: "text", text: val });
      textInput.value = "";
    }
  });

  if (token) {
    connectWS();
    checkOrientationGate();
  } else {
    connText.textContent = "Não pareado";
    showPairModal("Toque abaixo para vincular o controle à sessão atual da TV:");
  }
})();
