import { describe, expect, it } from 'vitest';
import { MODULE_NAME } from './index.js';

describe('scenario-design module marker', () => {
  it('identifies itself as the scenario-design bounded context', () => {
    expect(MODULE_NAME).toBe('scenario-design');
  });
});
