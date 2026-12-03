#!/usr/bin/env node
/**
 * Turns the OpenAPI contract into a static API reference.
 *
 * backend/openapi.yml is the single source: the handlers are checked against
 * it and the TypeScript types are generated from it, so the reference cannot
 * describe an endpoint the server does not serve.
 *
 * The output goes to public/docs, which Vite copies into the build and serves
 * as-is in development. It is written as files rather than one inlined page
 * because the CSP pins scripts to 'self': an inline <script> would be blocked
 * and the page would render empty.
 *
 * RapiDoc is a build-time dependency only; the browser receives its bundle as
 * a same-origin file with its license next to it, and the spec is fetched from
 * the same directory.
 */
import { copyFileSync, mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const outDir = resolve(root, 'public/docs/api')
const specSource = resolve(root, '../backend/openapi.yml')
const rapidocDir = resolve(root, 'node_modules/rapidoc/dist')

// A stale file from an earlier build would be copied into the bundle by Vite
// and served forever; emptying the directory keeps the output to exactly what
// this script writes.
rmSync(outDir, { recursive: true, force: true })
mkdirSync(outDir, { recursive: true })

// The spec keeps its YAML form: RapiDoc parses it in the browser, so there is
// no second copy of the contract to keep in sync with the Go tests.
copyFileSync(specSource, join(outDir, 'openapi.yaml'))
copyFileSync(join(rapidocDir, 'rapidoc-min.js'), join(outDir, 'rapidoc-min.js'))
// MIT requires the notice to travel with the build; the bundle header points
// at this file by name.
copyFileSync(
  join(rapidocDir, 'rapidoc-min.js.LICENSE.txt'),
  join(outDir, 'rapidoc-min.js.LICENSE.txt')
)

// No inline script: script-src is 'self'. The style block is allowed
// (style-src carries 'unsafe-inline') and only removes the default body gap.
const html = `<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>API 参考 · DDNS by DNSPod</title>
    <style>
      html,
      body {
        margin: 0;
        min-height: 100%;
      }
      rapi-doc {
        min-height: 100vh;
      }
    </style>
    <!-- RapiDoc ships as an ES module, so a classic script fails to parse it.
         Bundled third-party notices: rapidoc-min.js.LICENSE.txt -->
    <script type="module" src="./rapidoc-min.js"></script>
  </head>
  <body>
    <rapi-doc
      spec-url="./openapi.yaml"
      color-scheme="light"
      render-style="read"
      sort-tags="true"
      show-header="false"
    ></rapi-doc>
  </body>
</html>
`

// A file rather than a directory index: /docs/api/ would be a directory URL,
// and the static handler only serves paths that name a file.
writeFileSync(join(outDir, 'reference.html'), html)

console.log(`API reference -> ${outDir}`)
