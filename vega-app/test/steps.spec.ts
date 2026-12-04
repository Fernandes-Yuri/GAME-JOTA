import {
  SESSION_STEPS,
  connectionLabel,
  stepIndexFor,
  stepStates,
} from '../src/steps';

describe('steps', () => {
  it('tem exatamente 5 etapas na ordem do contrato', () => {
    expect(SESSION_STEPS.map(step => step.stage)).toEqual([
      'SEARCHING',
      'PROVISIONING',
      'BOOTSTRAPPING',
      'TUNNELING',
      'READY',
    ]);
  });

  it('mapeia stage para índice (-1 quando IDLE/ERROR/PAUSED)', () => {
    expect(stepIndexFor('SEARCHING')).toBe(0);
    expect(stepIndexFor('TUNNELING')).toBe(3);
    expect(stepIndexFor('READY')).toBe(4);
    expect(stepIndexFor('IDLE')).toBe(-1);
    expect(stepIndexFor('ERROR')).toBe(-1);
    expect(stepIndexFor(null)).toBe(-1);
  });

  it('marca anteriores como done, atual como active e seguintes pending', () => {
    expect(stepStates('BOOTSTRAPPING', 65)).toEqual([
      'done',
      'done',
      'active',
      'pending',
      'pending',
    ]);
  });

  it('READY/progress 100 marca todas como done', () => {
    expect(stepStates('READY', 100)).toEqual([
      'done',
      'done',
      'done',
      'done',
      'done',
    ]);
  });

  it('ERROR destaca a etapa corrente como erro', () => {
    expect(stepStates('ERROR', 0)[0]).toBe('error');
    expect(stepStates('ERROR', 0).slice(1)).toEqual([
      'pending',
      'pending',
      'pending',
      'pending',
    ]);
  });

  it('rotulo de conexao reflete o jota', () => {
    expect(connectionLabel(true)).toBe('jota online');
    expect(connectionLabel(false)).toBe('aguardando jota');
  });
});
