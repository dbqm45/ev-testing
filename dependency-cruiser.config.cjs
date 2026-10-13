/**
 * FF-1 (stack-decision.md, ADR-0002): import pakietu protokolu OCPP jest dozwolony
 * wylacznie w katalogu adaptera `packages/fleet-simulation/src/adapters/ocpp/**`.
 * Naruszenie psuje build (severity: error).
 */
/** @type {import('dependency-cruiser').IConfiguration} */
module.exports = {
  forbidden: [
    {
      name: 'no-ocpp-outside-adapter',
      severity: 'error',
      comment:
        'Pakiet protokolu OCPP (np. ocpp-rpc) wolno importowac tylko w ' +
        'packages/fleet-simulation/src/adapters/ocpp/** (ADR-0002, context-map.md R7).',
      from: {
        pathNot: '^packages/fleet-simulation/src/adapters/ocpp/',
      },
      to: {
        dependencyTypes: [
          'npm',
          'npm-dev',
          'npm-optional',
          'npm-peer',
          'npm-bundled',
          'npm-no-pkg',
        ],
        path: '(^|/)ocpp[^/]*(/|$)',
      },
    },
  ],
  options: {
    tsPreCompilationDeps: true,
    tsConfig: {
      fileName: 'tsconfig.json',
    },
    enhancedResolveOptions: {
      exportsFields: ['exports'],
      conditionNames: ['import', 'require', 'node', 'default'],
    },
    reporterOptions: {
      text: {
        highlightFocused: true,
      },
    },
  },
};
