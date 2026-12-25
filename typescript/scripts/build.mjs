// dist/esm and dist/cjs, each with its types: node scripts/build.mjs
import { execFileSync } from 'node:child_process';
import { existsSync, rmSync, writeFileSync } from 'node:fs';
import { createRequire } from 'node:module';
const at = (p) => new URL(`../${p}`, import.meta.url).pathname, tsc = createRequire(import.meta.url).resolve('typescript/bin/tsc'), roots = [at('node_modules/@types'), at('../../node_modules/@types')].filter(existsSync);
rmSync(at('dist'), { recursive: true, force: true });
const run = (...a) => execFileSync(process.execPath, [tsc, '-p', at('tsconfig.json'), '--typeRoots', roots.join(','), ...a], { stdio: 'inherit' });
run('--outDir', at('dist/esm'));
// (the kind of a module is what the nearest package.json says: it says so for the second build while it is made, and beside its files afterwards)
run('--outDir', at('dist/cjs'), '--module', 'CommonJS', '--moduleResolution', 'Node10', '--ignoreDeprecations', '5.0', '--verbatimModuleSyntax', 'false');
writeFileSync(at('dist/cjs/package.json'), '{ "type": "commonjs" }\n');
writeFileSync(at('dist/esm/package.json'), '{ "type": "module", "sideEffects": false }\n');
console.log('dist/esm and dist/cjs are made');
