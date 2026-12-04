/**
 * Testes do contrato de URLs do app da TV.
 *
 * O build injeta BUILD_ORCHESTRATOR_URL (APIs/QR em HTTP :8088) e
 * BUILD_PLAYER_URL (Selkies em HTTPS :8443, Secure Context). Sem injeção, o
 * app cai nos defaults de desenvolvimento (127.0.0.1). Nenhum IP é versionado.
 */

type ConfigModule = typeof import('../src/config');

function loadConfig(orchestratorUrl: string, playerUrl: string): ConfigModule {
  let mod: ConfigModule | null = null;
  jest.isolateModules(() => {
    jest.doMock('../src/build-config', () => ({
      BUILD_ORCHESTRATOR_URL: orchestratorUrl,
      BUILD_PLAYER_URL: playerUrl,
    }));
    mod = require('../src/config');
  });
  if (!mod) {
    throw new Error('config não carregou');
  }
  return mod;
}

describe('config', () => {
  it('sem injeção usa defaults de desenvolvimento (127.0.0.1:8088)', () => {
    const cfg = loadConfig('', '');
    expect(cfg.ORCHESTRATOR_URL).toBe('http://127.0.0.1:8088');
    expect(cfg.PLAYER_URL).toBe('http://127.0.0.1:8088/');
    expect(cfg.QR_URL).toBe('http://127.0.0.1:8088/api/qr.png');
  });

  it('injeção de produção: APIs em HTTP e player Selkies em HTTPS', () => {
    const cfg = loadConfig('http://jota.test:8088', 'https://jota.test:8443');
    expect(cfg.ORCHESTRATOR_URL).toBe('http://jota.test:8088');
    expect(cfg.PLAYER_URL).toBe('https://jota.test:8443/');
    expect(cfg.QR_URL).toBe('http://jota.test:8088/api/qr.png');
  });

  it('normaliza barras finais e mantém o player injetado', () => {
    const cfg = loadConfig('http://jota.test:8088/', 'https://jota.test:8443/');
    expect(cfg.ORCHESTRATOR_URL).toBe('http://jota.test:8088');
    expect(cfg.PLAYER_URL).toBe('https://jota.test:8443/');
  });

  it('sem player injetado, usa o orquestrador como player (fallback)', () => {
    const cfg = loadConfig('http://jota.test:8088', '');
    expect(cfg.PLAYER_URL).toBe('http://jota.test:8088/');
  });
});
