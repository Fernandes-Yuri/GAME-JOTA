# Política de Segurança

## Reportando vulnerabilidades

Se você encontrar alguma falha de segurança (por exemplo, bypass de autenticação no WebSocket/HTTP, execução indevida de comandos ou vazamento de credenciais), **não abra uma issue pública** com os detalhes exploráveis.

Envie um reporte privado via **GitHub Security Advisories** na aba *Security* do repositório ou entre em contato diretamente com o mantenedor.

## Boas práticas ao rodar o GAME-JOTA na sua rede

- **Uso exclusivo em rede local (LAN):** O `win-controller` foi projetado para rodar em rede doméstica confiável. Não exponha as portas `8787`/`8788` diretamente para a internet pública.
- **Token de pareamento:** Ao omitir `-token`, um token aleatório de 48 caracteres hex é gerado automaticamente e salvo com permissão `0600` no diretório de configuração do usuário.
- **Arquivo `voice.env`:** Guarde suas chaves (`GROQ_API_KEY`, `DEEPSEEK_API_KEY`) apenas localmente em `voice.env` (fora do Git) e restrinja permissões de leitura ao usuário do serviço.
- **Certificado CA local (`/ca.crt`):** A CA autoassinada é gerada localmente na sua máquina (`certs/ca.key` nunca sai do PC) apenas para habilitar HTTPS e acesso ao microfone no Safari/iOS dentro da LAN.
