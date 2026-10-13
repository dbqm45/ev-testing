import { describe, expect, it } from 'vitest';
import { MODULE_NAME } from './index.js';

describe('ci-pipeline-gateway module marker', () => {
  it('identifies itself as the ci-pipeline-gateway bounded context', () => {
    expect(MODULE_NAME).toBe('ci-pipeline-gateway');
  });
});
