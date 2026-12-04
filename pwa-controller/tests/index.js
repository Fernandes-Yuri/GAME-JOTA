// Shim de compatibilidade: Node 22+ removeu o argumento de DIRETÓRIO do
// test runner (`node --test pwa-controller/tests`). Este index.js apenas
// carrega as suítes reais, mantendo o comando combinado funcionando.
// Alternativas equivalentes: `node --test pwa-controller/tests/*.test.mjs`.
import("./profiles.test.mjs");
import("./console-mapping.test.mjs");
