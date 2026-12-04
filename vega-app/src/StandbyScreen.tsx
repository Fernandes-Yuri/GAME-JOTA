import * as React from 'react';
import {useEffect, useState} from 'react';
import {Image, StyleSheet, Text, View} from 'react-native';

import type {SessionStatus} from './api';
import {QR_RETRY_MS, QR_URL} from './config';
import {SESSION_STEPS, connectionLabel, stepStates, type StepState} from './steps';

interface StandbyScreenProps {
  status: SessionStatus | null;
  online: boolean;
  busy: boolean;
  /** Erro da última tentativa de iniciar a sessão (POST /api/session/start). */
  startError?: string | null;
}

const DOT_COLORS: Record<StepState, string> = {
  done: '#37e08a',
  active: '#8b7bff',
  pending: '#2c3242',
  error: '#ff5c6c',
};

const DOT_TEXT_COLORS: Record<StepState, string> = {
  done: '#04140c',
  active: '#ffffff',
  pending: '#6a7386',
  error: '#ffffff',
};

/**
 * Tela 1 — Standby/Pareamento.
 *
 * - Polling leve (~1s) do /api/status via App.
 * - QR do PWA vem como PNG pronto do jota (nada de lib de QR na TV).
 * - 5 etapas, mensagem, custo da GPU e dicas do controle.
 */
export const StandbyScreen = ({
  status,
  online,
  busy,
  startError,
}: StandbyScreenProps): React.ReactElement => {
  const [qrFailed, setQrFailed] = useState(false);
  const [qrAttempt, setQrAttempt] = useState(0);

  const stage = status ? status.stage : null;
  const progress = status ? Math.max(0, Math.min(100, status.progress || 0)) : 0;
  const qrToken = status ? status.session_token : undefined;
  const hourlyCost = status && status.instance && status.instance.dph;
  const costLabel = typeof hourlyCost === 'number'
    ? `$ ${hourlyCost.toFixed(3)}/h`
    : 'GPU sob demanda';

  // Token muda a cada sessão: força recarregar o PNG (e limpa o erro).
  useEffect(() => {
    setQrFailed(false);
  }, [qrToken]);

  // Enquanto o jota não responde (ou o PNG falhou), tenta de novo a cada 5s.
  useEffect(() => {
    if (online && !qrFailed) {
      return;
    }
    const timer = setInterval(() => {
      setQrAttempt(value => value + 1);
    }, QR_RETRY_MS);
    return () => clearInterval(timer);
  }, [online, qrFailed]);

  // Cache-busting: o QR muda com o token da sessão e com as tentativas.
  const qrUri = `${QR_URL}?v=${encodeURIComponent(qrToken || 'none')}&r=${qrAttempt}`;
  const showQr = online && !qrFailed;

  const states = stepStates(stage, progress);
  const isError = stage === 'ERROR';
  const message = !online
    ? 'Aguardando o jota…'
    : status
      ? status.message
      : 'Conectando…';
  const detail = !online
    ? 'Verifique o proxy HTTP (:8088) no homelab para parear o controle.'
    : startError
      ? `Falha ao iniciar (${startError}). Pressione OK para tentar de novo.`
      : isError
        ? status && status.error
          ? status.error
          : 'Falha inesperada — tente OK novamente.'
        : busy
          ? 'Enviando comando…'
          : 'Pressione OK para buscar uma GPU no Brasil.';

  return (
    <View style={styles.root}>
      <View style={styles.header}>
        <View style={styles.brand}>
          <Text style={styles.logo}>
            GAME<Text style={styles.logoAccent}>·</Text>JOTA
          </Text>
          <Text style={styles.tagline}>
            Jogue na TV · controle pelo seu celular
          </Text>
        </View>
        <View style={styles.badges}>
          <View
            style={[
              styles.badge,
              online ? styles.badgeOnline : styles.badgeOffline,
            ]}>
            <Text
              style={[
                styles.badgeText,
                online ? styles.badgeTextOnline : styles.badgeTextOffline,
              ]}>
              {connectionLabel(online)}
            </Text>
          </View>
          <View style={[styles.badge, styles.costBadge]}>
            <Text style={styles.costText}>{costLabel}</Text>
          </View>
        </View>
      </View>

      <View style={styles.body}>
        <View style={styles.qrPanel}>
          <Text style={styles.panelTitle}>PAREAR CONTROLE</Text>
          <View style={styles.qrFrame}>
            {showQr ? (
              <Image
                source={{uri: qrUri}}
                style={styles.qrImage}
                onError={() => setQrFailed(true)}
                onLoad={() => setQrFailed(false)}
              />
            ) : (
              <View style={styles.qrPlaceholder}>
                <Text style={styles.qrPlaceholderTitle}>
                  {online ? 'QR indisponível' : 'aguardando jota'}
                </Text>
                <Text style={styles.qrPlaceholderText}>
                  {online
                    ? 'o serviço não devolveu /api/qr.png'
                    : 'o QR aparece assim que o proxy :8088 responder'}
                </Text>
              </View>
            )}
          </View>
          <Text style={styles.qrHint}>
            Aponte a câmera do celular para o QR e abra o controle na tela.
          </Text>
        </View>

        <View style={styles.statusPanel}>
          <Text style={styles.panelTitle}>SESSÃO</Text>
          <Text style={[styles.message, isError && styles.messageError]}>
            {message}
          </Text>
          <Text style={[styles.detail, !!startError && styles.detailError]}>
            {detail}
          </Text>

          <View style={styles.progressTrack}>
            <View
              style={[
                styles.progressFill,
                {width: `${progress}%` as unknown as number},
                isError && styles.progressFillError,
              ]}
            />
          </View>
          <Text style={styles.progressLabel}>{progress}%</Text>

          <View style={styles.steps}>
            {SESSION_STEPS.map((step, index) => {
              const state = states[index];
              return (
                <View key={step.stage} style={styles.stepRow}>
                  <View
                    style={[styles.dot, {backgroundColor: DOT_COLORS[state]}]}>
                    <Text
                      style={[
                        styles.dotText,
                        {color: DOT_TEXT_COLORS[state]},
                      ]}>
                      {index + 1}
                    </Text>
                  </View>
                  <Text
                    style={[
                      styles.stepLabel,
                      state === 'pending' && styles.stepLabelPending,
                      state === 'error' && styles.stepLabelError,
                    ]}>
                    {step.label}
                  </Text>
                  <Text style={styles.stepHint}>{step.hint}</Text>
                </View>
              );
            })}
          </View>
        </View>
      </View>

      <View style={styles.footer}>
        <View style={styles.keyHint}>
          <Text style={styles.keyCap}>OK</Text>
          <Text style={styles.keyText}>iniciar sessão</Text>
        </View>
        <View style={styles.keyHint}>
          <Text style={styles.keyCap}>Voltar</Text>
          <Text style={styles.keyText}>encerrar</Text>
        </View>
        <Text style={styles.remoteHint}>
          use o controle remoto da TV
        </Text>
      </View>
    </View>
  );
};

const styles = StyleSheet.create({
  root: {
    flex: 1,
    backgroundColor: '#05070d',
    paddingHorizontal: 48,
    paddingVertical: 32,
  },
  header: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'flex-start',
  },
  brand: {
    flexDirection: 'column',
  },
  logo: {
    color: '#f2f5ff',
    fontSize: 44,
    fontWeight: '800',
    letterSpacing: 1,
  },
  logoAccent: {
    color: '#8b7bff',
  },
  tagline: {
    color: '#7d8598',
    fontSize: 16,
    marginTop: 4,
  },
  badges: {
    flexDirection: 'row',
    alignItems: 'center',
  },
  badge: {
    borderRadius: 999,
    paddingHorizontal: 16,
    paddingVertical: 8,
    marginLeft: 10,
    backgroundColor: '#141926',
  },
  badgeOnline: {
    backgroundColor: '#0d2a1d',
  },
  badgeOffline: {
    backgroundColor: '#2a1c0d',
  },
  badgeText: {
    fontSize: 14,
    fontWeight: '700',
    letterSpacing: 0.5,
  },
  badgeTextOnline: {
    color: '#37e08a',
  },
  badgeTextOffline: {
    color: '#ffb347',
  },
  costBadge: {
    backgroundColor: '#141926',
  },
  costText: {
    color: '#c8d0e4',
    fontSize: 14,
    fontWeight: '700',
    letterSpacing: 0.5,
  },
  body: {
    flex: 1,
    flexDirection: 'row',
    alignItems: 'stretch',
    marginTop: 28,
  },
  qrPanel: {
    width: '42%',
    backgroundColor: '#0b0f19',
    borderRadius: 20,
    borderWidth: 1,
    borderColor: '#1b2233',
    padding: 24,
    alignItems: 'center',
  },
  statusPanel: {
    flex: 1,
    backgroundColor: '#0b0f19',
    borderRadius: 20,
    borderWidth: 1,
    borderColor: '#1b2233',
    padding: 24,
    marginLeft: 24,
  },
  panelTitle: {
    color: '#6a7386',
    fontSize: 13,
    fontWeight: '700',
    letterSpacing: 2,
  },
  qrFrame: {
    width: 236,
    height: 236,
    borderRadius: 14,
    backgroundColor: '#ffffff',
    marginTop: 16,
    alignItems: 'center',
    justifyContent: 'center',
    overflow: 'hidden',
  },
  qrImage: {
    width: 220,
    height: 220,
  },
  qrPlaceholder: {
    width: 220,
    height: 220,
    borderRadius: 12,
    backgroundColor: '#0e1420',
    alignItems: 'center',
    justifyContent: 'center',
    paddingHorizontal: 16,
  },
  qrPlaceholderTitle: {
    color: '#ffb347',
    fontSize: 18,
    fontWeight: '700',
    textAlign: 'center',
  },
  qrPlaceholderText: {
    color: '#6a7386',
    fontSize: 13,
    textAlign: 'center',
    marginTop: 8,
    lineHeight: 18,
  },
  qrHint: {
    color: '#8b93a7',
    fontSize: 14,
    textAlign: 'center',
    marginTop: 16,
    lineHeight: 20,
  },
  message: {
    color: '#f2f5ff',
    fontSize: 26,
    fontWeight: '700',
    marginTop: 8,
  },
  messageError: {
    color: '#ff5c6c',
  },
  detail: {
    color: '#8b93a7',
    fontSize: 15,
    marginTop: 6,
    lineHeight: 21,
  },
  detailError: {
    color: '#ffb347',
  },
  progressTrack: {
    height: 8,
    borderRadius: 999,
    backgroundColor: '#1b2233',
    marginTop: 20,
    overflow: 'hidden',
  },
  progressFill: {
    height: 8,
    borderRadius: 999,
    backgroundColor: '#8b7bff',
  },
  progressFillError: {
    backgroundColor: '#ff5c6c',
  },
  progressLabel: {
    color: '#6a7386',
    fontSize: 12,
    marginTop: 6,
    alignSelf: 'flex-end',
  },
  steps: {
    marginTop: 14,
  },
  stepRow: {
    flexDirection: 'row',
    alignItems: 'center',
    marginBottom: 10,
  },
  dot: {
    width: 26,
    height: 26,
    borderRadius: 13,
    alignItems: 'center',
    justifyContent: 'center',
  },
  dotText: {
    fontSize: 13,
    fontWeight: '800',
  },
  stepLabel: {
    color: '#dfe5f2',
    fontSize: 16,
    fontWeight: '600',
    marginLeft: 12,
    width: 150,
  },
  stepLabelPending: {
    color: '#4e5668',
  },
  stepLabelError: {
    color: '#ff5c6c',
  },
  stepHint: {
    color: '#6a7386',
    fontSize: 13,
    flexShrink: 1,
  },
  footer: {
    flexDirection: 'row',
    alignItems: 'center',
    marginTop: 20,
  },
  keyHint: {
    flexDirection: 'row',
    alignItems: 'center',
    marginRight: 22,
  },
  keyCap: {
    color: '#05070d',
    backgroundColor: '#c8d0e4',
    fontSize: 13,
    fontWeight: '800',
    paddingHorizontal: 10,
    paddingVertical: 5,
    borderRadius: 6,
    overflow: 'hidden',
  },
  keyText: {
    color: '#8b93a7',
    fontSize: 14,
    marginLeft: 8,
  },
  remoteHint: {
    color: '#4e5668',
    fontSize: 13,
    marginLeft: 'auto',
  },
});
