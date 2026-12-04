import {ORCHESTRATOR_URL, REQUEST_TIMEOUT_MS} from './config';

/** Estágio atual da sessão (mesma semântica do SessionManager do orquestrador). */
export type SessionStage =
  | 'IDLE'
  | 'SEARCHING'
  | 'PROVISIONING'
  | 'BOOTSTRAPPING'
  | 'TUNNELING'
  | 'READY'
  | 'PAUSED'
  | 'STOPPING'
  | 'ERROR'
  | string;

export interface SessionInstance {
  id?: string;
  gpu?: string;
  region?: string;
  dph?: number;
  status?: string;
}

/** Payload de GET /api/status no proxy HTTP local :8088. */
export interface SessionStatus {
  stage: SessionStage;
  progress: number;
  message: string;
  error?: string | null;
  provider?: string;
  estimated_cost_usd?: number;
  stream_url?: string | null;
  session_token?: string;
  pair_url?: string;
  elapsed_sec?: number;
  controllers_connected?: number;
  instance?: SessionInstance | null;
}

function withTimeout<T>(promise: Promise<T>, timeoutMs: number): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => {
      reject(new Error('timeout'));
    }, timeoutMs);
    promise.then(
      value => {
        clearTimeout(timer);
        resolve(value);
      },
      error => {
        clearTimeout(timer);
        reject(error);
      },
    );
  });
}

async function request<T>(
  path: string,
  method: 'GET' | 'POST',
  timeoutMs: number,
): Promise<T> {
  const response = await withTimeout(
    fetch(`${ORCHESTRATOR_URL}${path}`, {
      method,
      headers: {
        Accept: 'application/json',
        // O orquestrador declara body em /api/session/* (StartRequest). Mandar
        // um JSON vazio evita 422 quando o proxy HTTP repassa o body.
        ...(method === 'POST' ? {'Content-Type': 'application/json'} : null),
      },
      ...(method === 'POST' ? {body: '{}'} : null),
    }),
    timeoutMs,
  );
  if (!response.ok) {
    throw new Error(`HTTP ${response.status}`);
  }
  return (await response.json()) as T;
}

/** Lê o status atual da sessão (1s no standby, 3s em jogo). */
export function fetchStatus(): Promise<SessionStatus> {
  return request<SessionStatus>('/api/status', 'GET', REQUEST_TIMEOUT_MS);
}

/** OK do controle: solicita uma GPU e inicia a sessão Selkies. */
export function startSession(): Promise<SessionStatus> {
  return request<SessionStatus>('/api/session/start', 'POST', 15000);
}

/**
 * Mantém a sessão viva enquanto a TV está na tela de jogo (watchdog de
 * ociosidade do orquestrador). Chamado em cada poll do jogo (~3 s).
 */
export function sendHeartbeat(): Promise<{ok: boolean}> {
  return request<{ok: boolean}>('/api/session/heartbeat', 'POST', REQUEST_TIMEOUT_MS);
}

/** Voltar/encerrar: sincroniza saves e destrói a instância da sessão. */
export function stopSession(): Promise<SessionStatus> {
  return request<SessionStatus>('/api/session/stop', 'POST', 20000);
}
