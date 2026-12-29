# List the available recipes.
default:
    @just --list

# Run every check.
check:
    #!/usr/bin/env bash
    set -euo pipefail
    untracked=$(git ls-files --others --exclude-standard)
    if [ -n "$untracked" ]; then
        echo "WARNING: untracked files are ignored by nix flake check:" >&2
        while IFS= read -r file; do
            printf '  %s\n' "$file" >&2
        done <<< "$untracked"
    fi
    nix flake check --option sandbox true

# Format the source files.
format:
    nix fmt
    (cd api && go fmt .)
    (cd app && go fmt ./...)
    (cd csi && go fmt ./...)
    (cd lib && go fmt ./...)

# Run an Alloy model and write its receipt and solutions to .alloy/<name>/.
model name:
    alloy6 exec -f -o ".alloy/{{name}}" "doc/engineering/models/{{name}}.als"

dev:
    nix run .#dev-stack

dev_build:
    nix build .#nixosConfigurations.dev.config.system.build.toplevel

app:
    nix run .#app -- start --config=./app/config.json

csi:
    nix run .#csi -- start --config=./csi/config.json

test:
    (cd app && just test)
    (cd lib && just test)
    (cd csi && just test)

test_short:
    (cd app && just test_short)
    (cd lib && go test -short ./...)
    (cd csi && go test -short ./...)

build:
    (cd app && just build)
    (cd csi && just build)

lint:
    (cd api && just lint)
    (cd app && just lint)
    (cd csi && just lint)
    (cd lib && just lint)
