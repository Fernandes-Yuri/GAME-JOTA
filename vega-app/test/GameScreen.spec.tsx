import {act, render} from '@testing-library/react-native';
import * as React from 'react';

jest.mock('@amazon-devices/react-native-kepler', () => ({
  StyleSheet: {
    create: (styles: unknown) => styles,
    flatten: (style: unknown) => style,
  },
  View: 'View',
  Text: 'Text',
}));

jest.mock('@amazon-devices/webview', () => ({WebView: 'WebView'}));

import {GAME_RETRY_MS, GameScreen} from '../src/GameScreen';

function findWebView(tree: unknown): any {
  let found: any = null;
  const walk = (node: any): void => {
    if (!node || typeof node === 'string' || found) {
      return;
    }
    if (node.type === 'WebView') {
      found = node;
      return;
    }
    if (Array.isArray(node.children)) {
      node.children.forEach(walk);
    }
  };
  walk(tree);
  return found;
}

function fireError(node: any): void {
  node.props.onError({
    nativeEvent: {code: 1, url: 'http://jota.test:8088/', description: 'falhou'},
  });
}

describe('GameScreen', () => {
  beforeEach(() => {
    jest.useFakeTimers();
    jest.spyOn(console, 'info').mockImplementation(() => {});
    jest.spyOn(console, 'error').mockImplementation(() => {});
    jest.spyOn(console, 'warn').mockImplementation(() => {});
  });

  afterEach(() => {
    jest.useRealTimers();
    jest.restoreAllMocks();
  });

  it('abre o Selkies fullscreen no proxy :8088 com áudio liberado', () => {
    const screen = render(<GameScreen url="http://jota.test:8088/" />);
    const webview = findWebView(screen.toJSON());
    expect(webview).toBeTruthy();
    expect(webview.props.source.uri).toBe('http://jota.test:8088/');
    expect(webview.props.mediaPlaybackRequiresUserAction).toBe(false);
    expect(webview.props.allowsDefaultMediaControl).toBe(true);
    expect(webview.props.allowSystemKeyEvents).toBe(true);
    screen.unmount();
  });

  it('onError mostra overlay e recarrega com cache-busting após 3s', () => {
    const screen = render(<GameScreen url="http://jota.test:8088/" />);
    act(() => {
      fireError(findWebView(screen.toJSON()));
    });

    expect(screen.getByText(/Reconectando ao jota/)).toBeTruthy();
    expect(findWebView(screen.toJSON()).props.source.uri).toBe(
      'http://jota.test:8088/',
    );

    act(() => {
      jest.advanceTimersByTime(GAME_RETRY_MS);
    });

    const reloaded = findWebView(screen.toJSON());
    expect(reloaded.props.source.uri).toBe('http://jota.test:8088/?retry=1');

    // Quando a página carrega, o overlay some.
    act(() => {
      reloaded.props.onLoad({nativeEvent: {url: 'http://jota.test:8088/'}});
    });
    expect(screen.queryByText(/Reconectando ao jota/)).toBeNull();
    screen.unmount();
  });

  it('onHttpError de sub-frame não recarrega a página principal', () => {
    const screen = render(<GameScreen url="http://jota.test:8088/" />);
    act(() => {
      findWebView(screen.toJSON()).props.onHttpError({
        nativeEvent: {
          url: 'http://jota.test:8088/asset.js',
          statusCode: 503,
          description: 'offline',
          isMainFrame: false,
        },
      });
    });

    expect(screen.queryByText(/Reconectando ao jota/)).toBeNull();
    act(() => {
      jest.advanceTimersByTime(GAME_RETRY_MS);
    });
    expect(findWebView(screen.toJSON()).props.source.uri).toBe(
      'http://jota.test:8088/',
    );
    screen.unmount();
  });

  it('onHttpError do main frame recarrega', () => {
    const screen = render(<GameScreen url="http://jota.test:8088/" />);
    act(() => {
      findWebView(screen.toJSON()).props.onHttpError({
        nativeEvent: {
          url: 'http://jota.test:8088/',
          statusCode: 503,
          description: 'túnel fora',
          isMainFrame: true,
        },
      });
    });
    act(() => {
      jest.advanceTimersByTime(GAME_RETRY_MS);
    });
    expect(findWebView(screen.toJSON()).props.source.uri).toBe(
      'http://jota.test:8088/?retry=1',
    );
    screen.unmount();
  });
});
