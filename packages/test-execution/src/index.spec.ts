import { describe, expect, it } from 'vitest';
import { MODULE_NAME } from './index.js';

describe('test-execution module marker', () => {
  it('identifies itself as the test-execution bounded context', () => {
    expect(MODULE_NAME).toBe('test-execution');
  });
});
