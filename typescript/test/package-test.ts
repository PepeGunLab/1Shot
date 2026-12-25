/* What package.json promises: every entry point is found with its types, by today's module resolution and by the old one (`module: commonjs` without more). Run: node --import tsx test/package-test.ts */
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 900) : ''}`); };
const root = fileURLToPath(new URL('..', import.meta.url)), P = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8')) as { exports: Record<string, unknown>; files: string[]; version: string }, at = '/app/node_modules/@pepegun/1shot';
/** the package as somebody has installed it. (What the build makes need not be there: a file of dist stands for its source) */
const real = (f: string): string => { const x = f.startsWith(at) ? f.slice(at.length + 1) : ''; return x === 'package.json' ? join(root, x) : /^dist\/(esm|cjs)\/package\.json$/.test(x) ? '' : x ? join(root, x.replace(/^dist\/(esm|cjs)\//, 'src/').replace(/\.d\.ts$/, '.ts').replace(/\.js$/, '.nothing')) : ''; };
const host: ts.ModuleResolutionHost = { fileExists: (f) => { const r = real(f); return r !== '' && existsSync(r); }, readFile: (f) => { const r = real(f); return r ? readFileSync(r, 'utf8') : undefined; }, directoryExists: (d) => at.startsWith(d) || d.startsWith(at) };
const entries = Object.keys(P.exports).filter((x) => x !== './package.json').map((x) => `@pepegun/1shot${x.slice(1)}`), M = ts.ModuleKind, R = ts.ModuleResolutionKind;
for (const [name, o, mode] of [['the old one, `module: commonjs`', { module: M.CommonJS, moduleResolution: R.Node10 }], ['the old one with ES modules', { module: M.ESNext, moduleResolution: R.Node10 }], ['Node\'s own, from an ES module', { module: M.NodeNext, moduleResolution: R.NodeNext }, M.ESNext], ['Node\'s own, from CommonJS', { module: M.NodeNext, moduleResolution: R.NodeNext }, M.CommonJS], ['a bundler\'s', { module: M.ESNext, moduleResolution: R.Bundler }]] as [string, ts.CompilerOptions, ts.ResolutionMode?][]) {
  const lost = entries.filter((x) => !ts.resolveModuleName(x, '/app/main.ts', o, host, undefined, undefined, mode).resolvedModule?.resolvedFileName.endsWith('.d.ts'));
  check(`P1 ${entries.length} entry points with their types, module resolution: ${name}`, entries.length === 5 && lost.length === 0, lost);
}
check('P2 the version is one: package.json, what the library says of itself, the changes', readFileSync(join(root, 'src/client.ts'), 'utf8').includes(`VERSION = '${P.version}'`) && readFileSync(join(root, 'CHANGELOG.md'), 'utf8').includes(`## ${P.version}`));
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
