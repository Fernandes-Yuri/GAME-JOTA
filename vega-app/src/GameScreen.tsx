import {WebView} from '@amazon-devices/webview';
import type {
  OnSslError,
  WebViewErrorEvent,
  WebViewHttpErrorEvent,
  WebViewNavigationEvent,
} from '@amazon-devices/webview/dist/types/WebViewTypes';
import * as React from 'react';
import {StyleSheet, Text, View} from 'react-native';

interface GameScreenProps {
  /** URL HTTPS do proxy local que encaminha o Selkies da GPU. */
  url: string;
  /** Chamado quando o player não recupera após o limite de recargas. */
  onFatalError?: () => void;
}

/** Recarga o WebView depois de 3s (túnel/Selkies ainda subindo). */
export const GAME_RETRY_MS = 3000;
/** Limite de recargas automáticas antes de deixar o App decidir (fallback). */
export const GAME_MAX_RETRIES = 5;

/**
 * Tela 2 — Jogo em tela cheia.
 *
 * Quando a sessão chega em READY, a UI de standby é DESMONTADA e sobra somente
 * o `com.amazon.webview` fullscreen com vídeo e áudio do Selkies.
 * O polling de sessão fica no App; aqui só cuidamos de auto-recuperação do
 * WebView (túnel abriu mas a página ainda não respondeu, queda de rede curta).
 *
 * Orçamento de RAM: nenhum HUD/timer recorrente — apenas um `View`/`Text`
 * enquanto a recarga está em andamento.
 */
export const GameScreen = React.memo(
  ({url, onFatalError}: GameScreenProps): React.ReactElement => {
    const [attempt, setAttempt] = React.useState(0);
    const [reconnecting, setReconnecting] = React.useState(false);
    const retryTimer = React.useRef<ReturnType<typeof setTimeout> | null>(null);
    const fatalNotified = React.useRef(false);

    const clearRetryTimer = React.useCallback(() => {
      if (retryTimer.current) {
        clearTimeout(retryTimer.current);
        retryTimer.current = null;
      }
    }, []);

    const scheduleRetry = React.useCallback(() => {
      setReconnecting(true);
      if (attempt >= GAME_MAX_RETRIES) {
        // Nunca deixar a TV numa tela preta pagando GPU: avisa o App para
        // voltar ao standby e encerrar/destruir a sessão.
        console.error('[GAME-JOTA] webview: limite de recargas atingido — encerrando sessão');
        setReconnecting(false);
        if (!fatalNotified.current) {
          fatalNotified.current = true;
          onFatalError?.();
        }
        return;
      }
      clearRetryTimer();
      retryTimer.current = setTimeout(() => {
        retryTimer.current = null;
        setAttempt(value => value + 1);
      }, GAME_RETRY_MS);
    }, [attempt, clearRetryTimer, onFatalError]);

    React.useEffect(() => clearRetryTimer, [clearRetryTimer]);

    // O player é servido pelo jota em HTTPS com certificado self-signed
    // (necessário para o Secure Context do Selkies/WebCodecs). Aceitamos o
    // certificado apenas para a tela de jogo; nenhum outro domínio é aberto.
    const handleSslError = React.useCallback<OnSslError>((sslError, callback) => {
      // Aceita o certificado local do jota APENAS para a origem do player.
      const origin = url.replace(/^(https?:\/\/[^/]+).*$/, '$1');
      if (origin && sslError.url.startsWith(origin)) {
        console.warn(
          `[GAME-JOTA] SSL (${sslError.code}: ${sslError.url}) — aceitando certificado local do jota`,
        );
        callback.proceed();
        return;
      }
      console.error(`[GAME-JOTA] SSL de origem inesperada recusado: ${sslError.url}`);
      callback.cancel();
    }, [url]);

    const handleLoad = React.useCallback((_event: WebViewNavigationEvent) => {
      setReconnecting(false);
      console.info('[GAME-JOTA] player carregado');
    }, []);

    const handleError = React.useCallback(
      ({
        nativeEvent: {code, url: failedUrl, description},
      }: WebViewErrorEvent) => {
        console.error(
          `[GAME-JOTA] webview onError (${code}: ${failedUrl}) ${description}`,
        );
        scheduleRetry();
      },
      [scheduleRetry],
    );

    const handleHttpError = React.useCallback(
      ({
        nativeEvent: {url: failedUrl, statusCode, description, isMainFrame},
      }: WebViewHttpErrorEvent) => {
        console.error(
          `[GAME-JOTA] webview onHttpError (${statusCode}: ${failedUrl}) ${description} main=${isMainFrame}`,
        );
        // Só recarrega a página principal; sub-recursos podem falhar sozinhos.
        if (isMainFrame) {
          scheduleRetry();
        }
      },
      [scheduleRetry],
    );

    const sourceUri =
      attempt > 0
        ? `${url}${url.indexOf('?') >= 0 ? '&' : '?'}retry=${attempt}`
        : url;

    return (
      <View style={styles.container}>
        <WebView
          key={attempt}
          style={styles.webview}
          allowSystemKeyEvents
          allowsDefaultMediaControl
          domStorageEnabled
          hasTVPreferredFocus
          javaScriptEnabled
          mediaPlaybackRequiresUserAction={false}
          mixedContentMode="compatibility"
          source={{uri: sourceUri}}
          onSslError={handleSslError}
          onLoad={handleLoad}
          onError={handleError}
          onHttpError={handleHttpError}
        />
        {reconnecting ? (
          <View pointerEvents="none" style={styles.overlay}>
            <Text style={styles.overlayText}>Reconectando ao jota…</Text>
          </View>
        ) : null}
      </View>
    );
  },
);

const styles = StyleSheet.create({
  container: {flex: 1, backgroundColor: '#000000'},
  webview: {flex: 1, backgroundColor: '#000000'},
  overlay: {
    position: 'absolute',
    left: 0,
    right: 0,
    bottom: 24,
    alignItems: 'center',
  },
  overlayText: {
    color: '#c8d0e4',
    backgroundColor: 'rgba(5, 7, 13, 0.82)',
    fontSize: 16,
    fontWeight: '600',
    paddingHorizontal: 18,
    paddingVertical: 10,
    borderRadius: 999,
    overflow: 'hidden',
  },
});
