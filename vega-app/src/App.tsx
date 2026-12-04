import {
  useHideSplashScreenCallback,
  useKeplerBackHandler,
  usePreventHideSplashScreen,
  useTVEventHandler,
} from '@amazon-devices/react-native-kepler';
import type {HWEvent} from '@amazon-devices/react-native-kepler';
import * as React from 'react';
import {useCallback, useEffect, useRef, useState} from 'react';

import {GameScreen} from './GameScreen';
import {StandbyScreen} from './StandbyScreen';
import {
  fetchStatus,
  sendHeartbeat,
  startSession,
  stopSession,
  type SessionStatus,
} from './api';
import {GAME_LOST_POLLS, PLAYER_URL, POLL_GAME_MS, POLL_STANDBY_MS} from './config';

type Screen = 'standby' | 'game';

/**
 * GAME-JOTA — app TV (Vega OS, .vpkg armv7).
 *
 * Fluxo:
 *  1. Splash nativo é segurado (`usePreventHideSplashScreen`) e escondido no
 *     primeiro frame do standby (`useHideSplashScreenCallback`).
 *  2. Standby/pareamento: polling leve do /api/status (~1s), QR pronto do jota.
 *  3. `stage === "READY"` => desmonta o standby e monta SÓ o webview fullscreen.
 *  4. Voltar no jogo => volta ao standby e encerra a sessão (POST /api/session/stop).
 *  5. Se a sessão cair (2 polls != READY) em jogo => volta sozinho ao standby.
 */
export const App = (): React.ReactElement => {
  const [screen, setScreen] = useState<Screen>('standby');
  const [status, setStatus] = useState<SessionStatus | null>(null);
  const [online, setOnline] = useState(false);
  const [busy, setBusy] = useState(false);
  const [startError, setStartError] = useState<string | null>(null);

  const screenRef = useRef<Screen>('standby');
  screenRef.current = screen;
  const statusRef = useRef<SessionStatus | null>(null);
  statusRef.current = status;
  const busyRef = useRef(false);
  const missRef = useRef(0);
  // Evita "re-entrar" no jogo logo após um Voltar/queda até o estágio mudar.
  const suppressAutoGameRef = useRef(false);

  // ---------------------------------------------------------------- splash --
  usePreventHideSplashScreen();
  const hideSplashScreen = useHideSplashScreenCallback();
  const hideSplashRef = useRef(hideSplashScreen);
  hideSplashRef.current = hideSplashScreen;

  useEffect(() => {
    // Esconde o splash quando a Tela 1 já renderizou.
    const timer = setTimeout(() => {
      hideSplashRef.current();
    }, 350);
    return () => clearTimeout(timer);
  }, []);

  // --------------------------------------------------------------- polling --
  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let inFlight = false;
    const interval = screen === 'game' ? POLL_GAME_MS : POLL_STANDBY_MS;

    const fallbackToStandby = () => {
      missRef.current = 0;
      suppressAutoGameRef.current = true;
      console.info('[GAME-JOTA] sessão caiu — voltando ao standby');
      setScreen('standby');
    };

    const tick = async () => {
      if (cancelled || inFlight) {
        return;
      }
      inFlight = true;
      try {
        const snapshot = await fetchStatus();
        if (cancelled) {
          return;
        }
        setStatus(snapshot);
        setOnline(true);
        // A TV na tela de jogo é um cliente ativo: renova o watchdog.
        if (screenRef.current === 'game' && snapshot.stage === 'READY') {
          void sendHeartbeat().catch(() => {});
        }
        if (snapshot.stage !== 'IDLE' && snapshot.stage !== 'ERROR') {
          setStartError(null);
        }
        if (screenRef.current === 'game') {
          if (snapshot.stage === 'READY') {
            missRef.current = 0;
          } else {
            missRef.current += 1;
            if (missRef.current >= GAME_LOST_POLLS) {
              fallbackToStandby();
            }
          }
        } else if (snapshot.stage === 'READY') {
          if (!suppressAutoGameRef.current) {
            console.info('[GAME-JOTA] READY — abrindo o player em tela cheia');
            setScreen('game');
          }
        } else {
          suppressAutoGameRef.current = false;
        }
      } catch (error) {
        if (cancelled) {
          return;
        }
        setOnline(false);
        if (screenRef.current === 'game') {
          missRef.current += 1;
          if (missRef.current >= GAME_LOST_POLLS) {
            fallbackToStandby();
          }
        }
      } finally {
        inFlight = false;
        if (!cancelled) {
          timer = setTimeout(tick, interval);
        }
      }
    };

    tick();
    return () => {
      cancelled = true;
      if (timer) {
        clearTimeout(timer);
      }
    };
  }, [screen]);

  // ---------------------------------------------------------------- actions --
  const handleStart = useCallback(async () => {
    if (busyRef.current) {
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setStartError(null);
    suppressAutoGameRef.current = false;
    missRef.current = 0;
    try {
      const snapshot = await startSession();
      setStatus(snapshot);
      setOnline(true);
      console.info('[GAME-JOTA] sessão iniciada (%s)', snapshot.stage);
    } catch (error) {
      const message = String(error);
      setStartError(message);
      console.warn('[GAME-JOTA] falha ao iniciar sessão: %s', message);
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }, []);

  const handleStop = useCallback(async () => {
    if (busyRef.current) {
      return;
    }
    busyRef.current = true;
    setBusy(true);
    try {
      const snapshot = await stopSession();
      setStatus(snapshot);
      setOnline(true);
      console.info('[GAME-JOTA] sessão encerrada (%s)', snapshot.stage);
    } catch (error) {
      setOnline(false);
      console.warn('[GAME-JOTA] falha ao encerrar sessão: %s', String(error));
    } finally {
      busyRef.current = false;
      setBusy(false);
    }
  }, []);

  // ------------------------------------------------------------ back button --
  const keplerBackHandler = useKeplerBackHandler();
  const keplerBackRef = useRef(keplerBackHandler);
  keplerBackRef.current = keplerBackHandler;

  const handleBack = useCallback(() => {
    const inGame = screenRef.current === 'game';
    const current = statusRef.current;
    setScreen('standby');
    suppressAutoGameRef.current = true;
    missRef.current = 0;

    if (inGame) {
      // Voltar no jogo: volta ao standby e encerra/destrói a sessão GPU.
      void handleStop();
      return;
    }
    if (!current || current.stage === 'IDLE' || current.stage === 'ERROR') {
      // Nada rodando: Voltar fecha o app.
      console.info('[GAME-JOTA] standby sem sessão — saindo do app');
      keplerBackRef.current.exitApp();
      return;
    }
    void handleStop();
  }, [handleStop]);

  const handleBackRef = useRef(handleBack);
  handleBackRef.current = handleBack;

  // Player irrecuperável (WebView falhou N vezes): volta ao standby e
  // encerra/destrói a GPU para nunca ficar em tela preta pagando sessão.
  const handleGameFatal = useCallback(() => {
    console.error('[GAME-JOTA] player irrecuperável — voltando ao standby e encerrando sessão');
    setScreen('standby');
    suppressAutoGameRef.current = true;
    missRef.current = 0;
    void handleStop();
  }, [handleStop]);

  useEffect(() => {
    const subscription = keplerBackHandler.addEventListener('backPress', () => {
      handleBackRef.current();
      return true;
    });
    return () => subscription.remove();
  }, [keplerBackHandler]);

  // --------------------------------------------------------- OK / select key --
  const handleOk = useCallback(() => {
    if (screenRef.current === 'game' || busyRef.current) {
      return;
    }
    void handleStart();
  }, [handleStart]);

  useTVEventHandler(
    useCallback(
      (event: HWEvent) => {
        // 0/undefined = pressionado; 1 = solto.
        if (event.eventKeyAction === 1) {
          return;
        }
        if (event.eventType === 'select' || event.eventType === 'enter') {
          handleOk();
        }
      },
      [handleOk],
    ),
  );

  // ------------------------------------------------------------------ render --
  if (screen === 'game') {
    return <GameScreen url={PLAYER_URL} onFatalError={handleGameFatal} />;
  }
  return (
    <StandbyScreen
      status={status}
      online={online}
      busy={busy}
      startError={startError}
    />
  );
};
