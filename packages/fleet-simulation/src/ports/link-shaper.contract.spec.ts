import { describe, expect, it } from 'vitest';
import { createNotImplementedLinkShaper } from './link-shaper.js';

// Test kontraktowy portu LinkShaper (context-map.md R8).
// Celowo czerwony do czasu implementacji adaptera (Toxiproxy / tc-netem) - szkielet kroku 001.
describe('LinkShaper port contract', () => {
  it('apply() rejects with "not implemented" until an adapter exists', async () => {
    const shaper = createNotImplementedLinkShaper();

    await expect(
      shaper.apply('link-1', { latencyMs: 100, jitterMs: 20, packetLossRatio: 0 }),
    ).rejects.toThrow('not implemented');
  });

  it('clear() rejects with "not implemented" until an adapter exists', async () => {
    const shaper = createNotImplementedLinkShaper();

    await expect(shaper.clear('link-1')).rejects.toThrow('not implemented');
  });
});
