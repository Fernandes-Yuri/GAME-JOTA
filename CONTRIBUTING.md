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
- **`win-controller/pwa/controller.js`:**
  - Mantido propositalmente em **ES5** (`var`, `function`, sem `let`/`const`, arrow functions ou template strings) para compatibilidade máxima com Safari antigo (ex.: iPhone 6s / iOS 15).

## Rodando os testes localmente

```bash
# Backend Go
(cd win-controller && go test -v ./...)

# Build Windows (cross-compile)
(cd win-controller && GOOS=windows GOARCH=amd64 go build -ldflags="-s -w -H=windowsgui" -o game-jota-win.exe .)

# Frontend PWA (Node 24+)
node --test win-controller/tests/console.test.mjs
```
