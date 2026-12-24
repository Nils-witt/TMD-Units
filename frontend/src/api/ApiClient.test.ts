import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, ApiError, probeCertificate } from './ApiClient';

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ApiClient', () => {
  it('renews the token once after a 401 and retries with the new one', async () => {
    let token = 'old';
    const sent: (string | null)[] = [];
    vi.stubGlobal('fetch', async (_path: string, init: RequestInit) => {
      sent.push(new Headers(init.headers).get('Authorization'));
      return sent.length === 1 ? json({ error: 'unauthorized' }, 401) : json([]);
    });
    const onSessionExpired = vi.fn();
    const api = new ApiClient({
      getToken: () => token,
      refreshSession: async () => {
        token = 'new';
        return true;
      },
      onSessionExpired,
    });

    await expect(api.listUsers()).resolves.toEqual([]);

    expect(sent).toEqual(['Bearer old', 'Bearer new']);
    expect(onSessionExpired).not.toHaveBeenCalled();
  });

  it('reports the session as expired when it cannot be renewed', async () => {
    vi.stubGlobal('fetch', async () => json({ error: 'unauthorized' }, 401));
    const onSessionExpired = vi.fn();
    const api = new ApiClient({
      getToken: () => 'old',
      refreshSession: async () => false,
      onSessionExpired,
    });

    await expect(api.listUsers()).rejects.toMatchObject({ status: 401 });
    expect(onSessionExpired).toHaveBeenCalledOnce();
  });

  it('neither retries without a token nor ends the session that followed', async () => {
    let token: string | null = 'old';
    const onSessionExpired = vi.fn();
    const fetchMock = vi.fn(async () => {
      token = null;
      return json({ error: 'unauthorized' }, 401);
    });
    vi.stubGlobal('fetch', fetchMock);
    const api = new ApiClient({
      getToken: () => token,
      refreshSession: async () => true,
      onSessionExpired,
    });

    await expect(api.listUsers()).rejects.toBeInstanceOf(ApiError);

    expect(fetchMock).toHaveBeenCalledOnce();
    expect(onSessionExpired).not.toHaveBeenCalled();
  });

  it('opens the unit events with the token as a subprotocol, or without one', () => {
    const protocols: unknown[] = [];
    vi.stubGlobal('window', { location: { href: 'https://units.example/units' } });
    vi.stubGlobal(
      'WebSocket',
      class {
        constructor(_url: URL, offered?: string[]) {
          protocols.push(offered);
        }
      },
    );

    new ApiClient({ getToken: () => 'abc' }).openUnitEvents();
    new ApiClient({ getToken: () => null }).openUnitEvents();

    expect(protocols).toEqual([['bearer', 'abc'], undefined]);
  });
});

describe('probeCertificate', () => {
  const answer = (res: Response) => vi.stubGlobal('fetch', vi.fn().mockResolvedValue(res));

  it('returns the account the certificate signs in', async () => {
    answer(json({ id: 1, username: 'ada' }));
    await expect(probeCertificate()).resolves.toEqual({
      status: 'accepted',
      user: { id: 1, username: 'ada' },
    });
  });

  it('tells a certificate without an account from no certificate', async () => {
    answer(json({ error: 'unknown client certificate user' }, 401));
    await expect(probeCertificate()).resolves.toEqual({ status: 'unknown' });
    answer(json({ error: 'unauthorized' }, 401));
    await expect(probeCertificate()).resolves.toEqual({ status: 'none' });
  });

  it('rejects when the server cannot tell', async () => {
    answer(json({ error: 'failed to check client certificate' }, 500));
    await expect(probeCertificate()).rejects.toMatchObject({ status: 500 });
  });
});
