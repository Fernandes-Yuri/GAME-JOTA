import {WebView} from '@amazon-devices/webview';
import type {
  WebViewErrorEvent,
  WebViewHttpErrorEvent,
  WebViewNavigationEvent,
} from '@amazon-devices/webview/dist/types/WebViewTypes';
import * as React from 'react';
import {StyleSheet, View} from 'react-native';

interface GameScreenProps {
  /** URL HTTP do proxy local que encaminha o Selkies da GPU. */
  url: string;
}

/**
 * Tela 2 — Jogo em tela cheia.
 *
 * Quando a sessão chega em READY, a UI de standby é DESMONTADA e sobra somente
 * o `com.amazon.webview` fullscreen com vídeo e áudio do Selkies.
 * Nenhum timer/HUD próprio aqui: o polling mínimo fica no App.
 */
export const GameScreen = React.memo(
  ({url}: GameScreenProps): React.ReactElement => {
    const handleLoad = React.useCallback((_event: WebViewNavigationEvent) => {
      console.info('[GAME-JOTA] player carregado');
    }, []);

    const handleError = React.useCallback(
      ({
        nativeEvent: {code, url: failedUrl, description},
      }: WebViewErrorEvent) => {
        console.error(
          `[GAME-JOTA] webview onError (${code}: ${failedUrl}) ${description}`,
        );
      },
      [],
    );

    const handleHttpError = React.useCallback(
      ({
        nativeEvent: {url: failedUrl, statusCode, description, isMainFrame},
      }: WebViewHttpErrorEvent) => {
        console.error(
          `[GAME-JOTA] webview onHttpError (${statusCode}: ${failedUrl}) ${description} main=${isMainFrame}`,
        );
      },
      [],
    );

    return (
      <View style={styles.container}>
        <WebView
          style={styles.webview}
          allowSystemKeyEvents
          allowsDefaultMediaControl
          domStorageEnabled
          hasTVPreferredFocus
          javaScriptEnabled
          mediaPlaybackRequiresUserAction={false}
          mixedContentMode="compatibility"
          source={{uri: url}}
          onLoad={handleLoad}
          onError={handleError}
          onHttpError={handleHttpError}
        />
      </View>
    );
  },
);

const styles = StyleSheet.create({
  container: {flex: 1, backgroundColor: '#000000'},
  webview: {flex: 1, backgroundColor: '#000000'},
});
