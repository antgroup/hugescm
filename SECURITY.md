# Security policy

## Reporting a vulnerability

Please do not open a public issue for a security problem. Use GitHub's private
vulnerability reporting on the repository (Security → Report a vulnerability)
or contact the maintainers through the security contact listed in the
repository profile.

Include:

- the affected version or commit;
- the platform and build;
- reproduction steps or a proof of concept;
- the impact you believe it has.

We will acknowledge the report, investigate, and coordinate a fix and
disclosure. Please give us reasonable time before publishing details.

## Scope

The desktop client reads repository data and can write to the worktree and the
index through the same verbs as the CLI. Reports about path traversal, command
injection, credential exposure, malicious repository content, and unsafe
handling of untrusted files are in scope.

Third-party dependencies should be reported upstream when the issue is in the
dependency; tell us as well so we can pin or patch.