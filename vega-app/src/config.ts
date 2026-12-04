import {BUILD_ORCHESTRATOR_URL, BUILD_PLAYER_URL} from './build-config';

/**
 * URL base do proxy HTTP/orquestrador na porta 8088 do homelab `jota`.
 *
 * O valor real da LAN é injetado em build time pelo
 * `scripts/vega/build-vega-app.sh` (env `VEGA_ORCHESTRATOR_URL`). O default
 * abaixo aponta para a própria máquina apenas para desenvolvimento local —
 * nenhum IP privado fica versionado.
 */
const DEFAULT_ORCHESTRATOR_URL = 'http://127.0.0.1:8088';

export const ORCHESTRATOR_URL: string = (
  BUILD_ORCHESTRATOR_URL || DEFAULT_ORCHESTRATOR_URL
).replace(/\/+$/, '');

/**
 * Selkies em tela cheia. O Selkies/WebCodecs exige Secure Context, então o
 * player usa HTTPS (certificado local aceito pelo WebView) — as APIs seguem em
 * HTTP :8088 para o fetch da TV funcionar sem TLS.
 */
export const PLAYER_URL: string = `${(BUILD_PLAYER_URL || `${ORCHESTRATOR_URL}/`).replace(/\/+$/, '')}/`;

/** PNG do QR de pareamento do PWA (gerado pelo jota — nenhuma lib de QR na TV). */
export const QR_URL: string = `${ORCHESTRATOR_URL}/api/qr.png`;

/** Polling leve: 1s no standby; 3s durante o jogo (orçamento de RAM/CPU da TV). */
export const POLL_STANDBY_MS = 1000;
export const POLL_GAME_MS = 3000;

/** Timeout curto para não empilhar requisições quando o jota está fora do ar. */
export const REQUEST_TIMEOUT_MS = 2500;

/** Retry do PNG do QR enquanto o jota ainda não subiu. */
export const QR_RETRY_MS = 5000;

/** Nº de polls consecutivos != READY em jogo antes de voltar ao standby. */
export const GAME_LOST_POLLS = 2;
