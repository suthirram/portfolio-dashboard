# Frontend startup fails with missing Vite

* Status: Resolved
* Last verified: 2026-12-27
* Environment: local frontend, npm 11.21.3
* Related: [Local preview server](local-preview-access.md)

## Problem and trigger

`make frontend` stopped with `sh: vite: command not found` and exit 127.

## Reproduction and diagnostic aids

From the repository root, run `ls frontend/node_modules/.bin/vite`.
The executable was missing.

## Cause and evidence

The frontend declares Vite as a development dependency and calls it in
the dev script. The local installation lacked the executable npm needs.

## Solution

Run `npm --prefix frontend ci --include=dev` from the repository root.
This rebuilds the frontend dependency directory from its lockfile.

## Verification

After installation, `make frontend` reported Vite 8.4.4 ready on port 3000.
