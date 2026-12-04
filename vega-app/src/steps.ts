import type {SessionStage} from './api';

export type StepState = 'done' | 'active' | 'pending' | 'error';

export interface SessionStep {
  stage: SessionStage;
  label: string;
  hint: string;
}

/** As 5 etapas visíveis na TV (mesmos nomes do HUD do PWA e do orquestrador). */
export const SESSION_STEPS: SessionStep[] = [
  {stage: 'SEARCHING', label: 'Recursos', hint: 'verificando o jota'},
  {stage: 'PROVISIONING', label: 'Kiosk', hint: 'subindo Xvfb + Chromium'},
  {stage: 'BOOTSTRAPPING', label: 'Navegador', hint: 'uBO Lite e bloqueio'},
  {stage: 'TUNNELING', label: 'Stream', hint: 'abrindo :8088'},
  {stage: 'READY', label: 'Pronto', hint: 'abrir tela de jogo'},
];

const STAGE_INDEX: Record<string, number> = {
  SEARCHING: 0,
  PROVISIONING: 1,
  BOOTSTRAPPING: 2,
  TUNNELING: 3,
  READY: 4,
};

/** Índice (0..4) da etapa atual; -1 quando IDLE/ERROR/PAUSED. */
export function stepIndexFor(stage: SessionStage | null | undefined): number {
  if (!stage) {
    return -1;
  }
  const index = STAGE_INDEX[stage];
  return index === undefined ? -1 : index;
}

/** Calcula o estado visual de cada uma das 5 etapas. */
export function stepStates(
  stage: SessionStage | null | undefined,
  progress: number,
): StepState[] {
  const current = stepIndexFor(stage);
  return SESSION_STEPS.map((_step, index) => {
    if (stage === 'ERROR') {
      return index === Math.max(0, current) ? 'error' : 'pending';
    }
    if (stage === 'READY' || progress >= 100) {
      return 'done';
    }
    if (index < current) {
      return 'done';
    }
    if (index === current) {
      return 'active';
    }
    return 'pending';
  });
}

/** Rótulo curto do estado da conexão exibido no cabeçalho. */
export function connectionLabel(online: boolean): string {
  return online ? 'jota online' : 'aguardando jota';
}
