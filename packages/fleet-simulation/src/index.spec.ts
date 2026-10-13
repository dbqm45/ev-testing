import { describe, expect, it } from 'vitest';
import { MODULE_NAME } from './index.js';

describe('fleet-simulation module marker', () => {
  it('identifies itself as the fleet-simulation bounded context', () => {
    expect(MODULE_NAME).toBe('fleet-simulation');
  });
});
