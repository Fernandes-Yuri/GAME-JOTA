(function () {
  "use strict";
  var library = document.getElementById("library");

  function post(path, payload) {
    return fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload)
    });
  }

  function launchButton(button, path, id) {
    button.addEventListener("click", function () {
      button.classList.add("launching");
      post(path, { id: id }).then(function (response) {
        if (!response.ok) throw new Error("Não foi possível abrir");
        window.setTimeout(function () { button.classList.remove("launching"); }, 1000);
      }).catch(function () {
        button.classList.remove("launching");
        window.alert("Não foi possível abrir este jogo.");
      });
    });
  }

  Array.prototype.forEach.call(document.querySelectorAll("[data-app]"), function (button) {
    launchButton(button, "/api/launch/app", button.getAttribute("data-app"));
  });

  function render(games) {
    library.innerHTML = "";
    if (!games.length) {
      library.innerHTML = '<p class="empty">Sua biblioteca R2 está vazia. Os jogos Web e Linux continuam disponíveis.</p>';
      return;
    }
    games.forEach(function (game) {
      var button = document.createElement("button");
      button.innerHTML = "<b>🎮</b><strong></strong><small></small>";
      button.querySelector("strong").textContent = game.name;
      button.querySelector("small").textContent = game.system;
      launchButton(button, "/api/launch/game", game.id);
      library.appendChild(button);
    });
  }

  function refresh() {
    fetch("/api/library", { cache: "no-store" })
      .then(function (response) { return response.json(); })
      .then(function (data) { render(data.games || []); })
      .catch(function () { render([]); });
  }

  document.getElementById("refresh").addEventListener("click", refresh);
  refresh();
  // O sync do R2 pode terminar depois do boot do hub: recarrega a biblioteca.
  window.setInterval(refresh, 15000);
}());
