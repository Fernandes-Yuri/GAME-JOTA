# Contribuindo com o GAME-JOTA

Contribuições, correções de bugs, novos perfis de controle e melhorias na assistente de voz **Íris** são muito bem-vindas!

## Fluxo de contribuição

1. Faça um fork e crie uma branch descritiva a partir de `main` (`feat/...`, `fix/...`, `docs/...`).
2. Mantenha os PRs focados e com testes automatizados cobrindo o comportamento alterado.
3. Nunca comite segredos, tokens, arquivos `.env`, certificados (`.crt`/`.key`) ou binários compilados (`.exe`).

## Regras importantes do código

- **`win-controller/` (Go):**
  - Zero dependências de terceiros — apenas biblioteca padrão do Go (`go.mod` limpo).
  - Código específico de Windows fica isolado em arquivos `*_windows.go` com build tag `//go:build windows` e respectivo stub `*_stub.go` (`//go:build !windows`) para que `go test ./...` rode em Linux/macOS/CI.
- **`win-controller/pwa/controller.js` e `pwa-controller/controller.js`:**
  - Mantidos propositalmente em **ES5** (`var`, `function`, sem `let`/`const`, arrow functions ou template strings) para compatibilidade máxima com Safari antigo (ex.: iPhone 6s / iOS 15).
  - Não alterar `pwa-controller/` ao evoluir `win-controller/pwa/` (o diretório original preserva o contrato de testes de `orchestrator/`).

## Rodando os testes localmente

```bash
# Windows Direct Controller (Go) + PWA (Node)
(cd win-controller && go test -v ./...)
node --test win-controller/tests/console.test.mjs

# Orquestrador / Hub / PWA legado (opcional)
python -m pytest orchestrator/tests console-hub/tests -q
node --test pwa-controller/tests
```
