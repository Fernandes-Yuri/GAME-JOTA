import {act, render, waitFor} from '@testing-library/react-native';
import * as React from 'react';

import type {SessionStatus} from '../src/api';

const mockHandlers: {
  back: null | (() => boolean | void);
  tv: null | ((event: unknown) => void);
} = {back: null, tv: null};
const mockExitApp = jest.fn();
const mockStopSession = jest.fn();
const mockStartSession = jest.fn();
const mockFetchStatus = jest.fn();
const mockSendHeartbeat = jest.fn();

// O App roda sobre `@amazon-devices/react-native-kepler` (mapeado de
// `react-native` no jest.config): mockamos hooks de TV/back e componentes.
jest.mock('@amazon-devices/react-native-kepler', () => ({
  usePreventHideSplashScreen: () => {},
  useHideSplashScreenCallback: () => () => {},
  useKeplerBackHandler: () => ({
    addEventListener: (
      _event: string,
      handler: () => boolean | void,
    ): {remove: () => void} => {
      mockHandlers.back = handler;
      return {
        remove: () => {
          mockHandlers.back = null;
        },
      };
    },
    exitApp: mockExitApp,
  }),
  useTVEventHandler: (handler: (event: unknown) => void) => {
    mockHandlers.tv = handler;
  },
  StyleSheet: {
    create: (styles: unknown) => styles,
    flatten: (style: unknown) => style,
  },
  View: 'View',
  Text: 'Text',
  Image: 'Image',
}));

jest.mock('@amazon-devices/webview', () => ({WebView: 'WebView'}));

jest.mock('../src/api', () => ({
  fetchStatus: (...args: unknown[]) => mockFetchStatus(...args),
  sendHeartbeat: (...args: unknown[]) => mockSendHeartbeat(...args),
  startSession: (...args: unknown[]) => mockStartSession(...args),
  stopSession: (...args: unknown[]) => mockStopSession(...args),
}));

jest.mock('../src/config', () => ({
  ORCHESTRATOR_URL: 'http://jota.test:8088',
  PLAYER_URL: 'https://jota.test:8443/',
  QR_URL: 'http://jota.test:8088/api/qr.png',
  POLL_STANDBY_MS: 15,
  POLL_GAME_MS: 15,
  REQUEST_TIMEOUT_MS: 500,
  QR_RETRY_MS: 1000,
  GAME_LOST_POLLS: 2,
}));

import {App} from '../src/App';

function snapshot(stage: SessionStatus['stage'], extra: Partial<SessionStatus> = {}): SessionStatus {
  return {
    stage,
    progress: stage === 'READY' ? 100 : 0,
    message: `msg-${stage}`,
    session_token: 'tok',
    estimated_cost_usd: 0,
    stream_url: stage === 'READY' ? 'http://jota.test:8088/' : null,
    ...extra,
  };
}

function treeHasWebView(tree: unknown): boolean {
  let found = false;
  const walk = (node: any): void => {
    if (!node || typeof node === 'string' || found) {
      return;
    }
    if (node.type === 'WebView') {
      found = true;
      return;
    }
    if (Array.isArray(node.children)) {
      node.children.forEach(walk);
    }
  };
  walk(tree);
  return found;
}

describe('App', () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockHandlers.back = null;
    mockHandlers.tv = null;
    mockFetchStatus.mockResolvedValue(snapshot('IDLE'));
    mockStartSession.mockResolvedValue(snapshot('SEARCHING'));
    mockStopSession.mockResolvedValue(snapshot('IDLE'));
    mockSendHeartbeat.mockResolvedValue({ok: true});
  });

  it('monta o standby e chama start no OK do controle', async () => {
    const screen = render(<App />);
    await waitFor(() => {
      expect(screen.getByText(/PAREAR CONTROLE/)).toBeTruthy();
    });
    expect(treeHasWebView(screen.toJSON())).toBe(false);

    expect(mockHandlers.tv).toBeTruthy();
    act(() => {
      mockHandlers.tv!({eventType: 'select', eventKeyAction: 0});
    });
    await waitFor(() => {
      expect(mockStartSession).toHaveBeenCalledTimes(1);
    });
  });

  it('stage READY desmonta o standby e monta só o WebView fullscreen', async () => {
    mockFetchStatus.mockResolvedValue(snapshot('READY'));
    const screen = render(<App />);

    await waitFor(() => {
      expect(treeHasWebView(screen.toJSON())).toBe(true);
    });
    // O standby não deve continuar na árvore.
    expect(screen.queryByText(/PAREAR CONTROLE/)).toBeNull();
    // O WebView carrega a raiz do proxy HTTP (Selkies da GPU).
    let uri = '';
    const walk = (node: any): void => {
      if (!node || typeof node === 'string') {
        return;
      }
      if (node.type === 'WebView') {
        uri = node.props.source.uri;
      }
      if (Array.isArray(node.children)) {
        node.children.forEach(walk);
      }
    };
    walk(screen.toJSON());
    expect(uri).toBe('https://jota.test:8443/');
  });

  it('em jogo a TV envia heartbeat para o watchdog não derrubar a sessão', async () => {
    mockFetchStatus.mockResolvedValue(snapshot('READY'));
    const screen = render(<App />);
    await waitFor(() => {
      expect(treeHasWebView(screen.toJSON())).toBe(true);
    });
    await waitFor(() => {
      expect(mockSendHeartbeat).toHaveBeenCalled();
    });
    screen.unmount();
  });

  it('Voltar no jogo desmonta o WebView, volta ao standby e chama stop', async () => {
    mockFetchStatus.mockResolvedValue(snapshot('READY'));
    const screen = render(<App />);
    await waitFor(() => {
      expect(treeHasWebView(screen.toJSON())).toBe(true);
    });

    expect(mockHandlers.back).toBeTruthy();
    act(() => {
      mockHandlers.back!();
    });

    await waitFor(() => {
      expect(mockStopSession).toHaveBeenCalledTimes(1);
    });
    await waitFor(() => {
      expect(treeHasWebView(screen.toJSON())).toBe(false);
      expect(screen.getByText(/PAREAR CONTROLE/)).toBeTruthy();
    });
  });

  it('sessão cai (2 polls != READY) volta sozinho ao standby', async () => {
    mockFetchStatus.mockResolvedValue(snapshot('READY'));
    const screen = render(<App />);
    await waitFor(() => {
      expect(treeHasWebView(screen.toJSON())).toBe(true);
    });

    mockFetchStatus.mockResolvedValue(snapshot('STOPPING'));
    await waitFor(
      () => {
        expect(treeHasWebView(screen.toJSON())).toBe(false);
        expect(screen.getByText(/PAREAR CONTROLE/)).toBeTruthy();
      },
      {timeout: 3000},
    );
  });

  it('stage ERROR/PAUSED nunca monta a tela de jogo', async () => {
    for (const stage of ['ERROR', 'PAUSED'] as const) {
      mockFetchStatus.mockResolvedValue(snapshot(stage));
      const screen = render(<App />);
      await waitFor(() => {
        expect(screen.getByText(`msg-${stage}`)).toBeTruthy();
      });
      expect(treeHasWebView(screen.toJSON())).toBe(false);
      screen.unmount();
    }
  });

  it('Voltar no standby sem sessão (IDLE) fecha o app', async () => {
    render(<App />);
    await waitFor(() => {
      expect(mockFetchStatus).toHaveBeenCalled();
    });
    act(() => {
      mockHandlers.back!();
    });
    expect(mockExitApp).toHaveBeenCalledTimes(1);
    expect(mockStopSession).not.toHaveBeenCalled();
  });
});
