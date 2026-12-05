// Commit messages and PR titles follow Conventional Commits.
// The same rules run in the commit-msg hook and on every PR title in CI.
// Types and scopes are listed in CONTRIBUTING.md.
export default {
  extends: ['@commitlint/config-conventional'],
  // Dependabot writes "Bump" with a capital letter, and its group titles can
  // run past 72 characters. Skip only its generated messages, which use the
  // prefixes set in .github/dependabot.yml.
  ignores: [
    (message) => /^(build\(deps(-dev)?\)|ci(\(deps\))?): Bump /.test(message),
  ],
  rules: {
    'header-max-length': [2, 'always', 72],
    // A warning, not an error: an unlisted scope is allowed but flagged.
    'scope-enum': [
      1,
      'always',
      [
        'server',
        'web',
        'sw',
        'api',
        'pairing',
        'transfers',
        'uploads',
        'push',
        'deploy',
        'docs',
        'ci',
        'deps',
        'deps-dev',
      ],
    ],
  },
};
