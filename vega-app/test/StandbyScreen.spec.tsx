import {render} from '@testing-library/react-native';
import * as React from 'react';

import type {SessionStatus} from '../src/api';
import {StandbyScreen} from '../src/StandbyScreen';

// O app roda sobre `@amazon-devices/react-native-kepler` (mapeado de
// `react-native` no jest.config). Nos testes basta a camada de componentes.
jest.mock('@amazon-devices/react-native-kepler', () => ({
  StyleSheet: {
    create: (styles: unknown) => styles,
    flatten: (style: unknown) => style,
  },
  View: 'View',
  Text: 'Text',
  Image: 'Image',
}));

const readyStatus: SessionStatus = {
  stage: 'READY',
  progress: 100,
  message: '5/5 Pronto! Jota local',
  session_token: 'token-abc',
  estimated_cost_usd: 0,
  stream_url: 'http://localhost:8088/',
};

function collectImageUris(tree: unknown): string[] {
  const uris: string[] = [];
  const walk = (node: any): void => {
    if (!node || typeof node === 'string') {
      return;
    }
    if (node.type === 'Image' && node.props && node.props.source) {
      if (node.props.source.uri) {
        uris.push(node.props.source.uri);
      }
    }
    if (Array.isArray(node.children)) {
      node.children.forEach(walk);
    }
  };
  walk(tree);
  return uris;
}

describe('StandbyScreen', () => {
  it('mostra "aguardando jota" quando o :8088 está fora do ar', () => {
    const screen = render(
      <StandbyScreen status={null} online={false} busy={false} />,
    );
    expect(screen.getAllByText(/aguardando jota/i).length).toBeGreaterThan(0);
    expect(screen.getByText(/PAREAR CONTROLE/)).toBeTruthy();
    expect(screen.getByText(/GPU sob demanda/)).toBeTruthy();
  });

  it('mostra as 5 etapas e a mensagem de status', () => {
    const screen = render(
      <StandbyScreen status={readyStatus} online busy={false} />,
    );
    expect(screen.getByText('5/5 Pronto! Jota local')).toBeTruthy();
    for (const label of ['Recursos', 'Kiosk', 'Navegador', 'Stream', 'Pronto']) {
      expect(screen.getByText(label)).toBeTruthy();
    }
    expect(screen.getByText('100%')).toBeTruthy();
    expect(screen.getByText('jota online')).toBeTruthy();
  });

  it('exibe o PNG do QR vindo do jota com cache-busting pelo token', () => {
    const screen = render(
      <StandbyScreen status={readyStatus} online busy={false} />,
    );
    const uris = collectImageUris(screen.toJSON());
    expect(uris.length).toBe(1);
    expect(uris[0]).toContain('/api/qr.png');
    expect(uris[0]).toContain('token-abc');
  });

  it('não monta <Image> de QR quando o jota está offline', () => {
    const screen = render(
      <StandbyScreen status={null} online={false} busy={false} />,
    );
    expect(collectImageUris(screen.toJSON())).toHaveLength(0);
  });
});
