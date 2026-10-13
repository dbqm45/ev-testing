import { describe, expect, it } from 'vitest';
import { createNotImplementedOcppTransport } from './ocpp-transport.js';

// Test kontraktowy portu OcppTransport (context-map.md R7, ADR-0002).
// Celowo czerwony do czasu implementacji adaptera (ocpp-rpc) - szkielet kroku 001.
describe('OcppTransport port contract', () => {
  it('connect() rejects with "not implemented" until an adapter exists', async () => {
    const transport = createNotImplementedOcppTransport();

    await expect(transport.connect({ url: 'wss://cpms.example/ocpp/CP1' })).rejects.toThrow(
      'not implemented',
    );
  });

  it('sendCall() rejects with "not implemented" until an adapter exists', async () => {
    const transport = createNotImplementedOcppTransport();

    await expect(
      transport.sendCall({ name: 'BootNotification' }, { chargePointVendor: 'Acme' }),
    ).rejects.toThrow('not implemented');
  });

  it('disconnect() rejects with "not implemented" until an adapter exists', async () => {
    const transport = createNotImplementedOcppTransport();

    await expect(transport.disconnect()).rejects.toThrow('not implemented');
  });

  it('onIncomingCall() throws synchronously with "not implemented" until an adapter exists', () => {
    const transport = createNotImplementedOcppTransport();

    expect(() => transport.onIncomingCall(() => Promise.resolve({ ok: true, value: {} }))).toThrow(
      'not implemented',
    );
  });
});
