# Oni Helper

Work on `unstable-dev` unless the owner explicitly specifies another development branch. Never edit or push directly to `main` or `master`. Keep the `recovered` tag intact.

Use Prowl Engine for code discovery, starting with `prowl search "<task>"`. Use the Ponytail skill for coding and review. Log every change and its verification in the Ryoku work journal when working in the home tree. Preserve the user's active configuration and browser registration during tests. Add regression tests for significant defects, run the affected suite and record any untested behavior.

`cmd/oni-helper` owns the service, shortcuts and native bridge. `ui` owns the Quickshell surfaces. `browser` owns the extension and per-browser registration. `internal/engine` connects the original assistant to the configured model. Keep model access explicit and local by default. Never commit credentials or real selections.

See [README.md](README.md) for the test commands. Run the integration tests on their private displays. Keep release keys, model configuration, generated indexes and local installations out of Git.
