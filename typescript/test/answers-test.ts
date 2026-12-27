/* Every field of every recorded answer of the service (fixtures/answers.json) is in types.ts, with a type that fits: the TypeScript compiler is asked. Run: node --import tsx test/answers-test.ts */
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import ts from 'typescript';

let passed = 0, failed = 0;
const check = (n: string, ok: boolean, extra: unknown = ''): void => { if (ok) passed++; else failed++; console.log(`${ok ? 'PASS' : 'FAIL'}  ${n}${!ok && extra !== '' ? '  ' + JSON.stringify(extra).slice(0, 1200) : ''}`); };
const here = dirname(fileURLToPath(import.meta.url)), A = JSON.parse(readFileSync(join(here, '../../fixtures/answers.json'), 'utf8')) as Record<string, { status: number; answer: Record<string, unknown> }>;
{
  const typeOf = (k: string): string => (k.startsWith('quote_') ? 'Quote' : k.startsWith('build_') ? 'Build' : k.startsWith('track_') ? 'Track' : k.startsWith('tokens') ? 'TokenPage' : k.startsWith('unlock') ? 'Unlock' : /^coin(_|$)/.test(k) ? 'CoinPage' : /^me(_|$)/.test(k) ? 'Me' : ({ stats: 'Stats', coins: 'Coins', health: 'Health', token: 'Token', pools: 'PoolPage', venues: 'Venues', balances: 'Balances', latest: 'LatestSwaps' } as Record<string, string>)[k] ?? '');
  const good = Object.entries(A).filter(([, v]) => v.status === 200), text = `import type * as T from '../src/types.js';\n${good.map(([k, v]) => `export const ${k} = ${JSON.stringify(v.answer)} satisfies T.${typeOf(k)};`).join('\n')}\n`, at = join(here, 'answers.generated.ts');
  const o: ts.CompilerOptions = { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.NodeNext, moduleResolution: ts.ModuleResolutionKind.NodeNext, strict: true, noEmit: true, skipLibCheck: true, types: [] }, host = ts.createCompilerHost(o), read = host.getSourceFile.bind(host), exists = host.fileExists.bind(host);
  host.fileExists = (f) => f === at || exists(f);
  host.getSourceFile = (f, l, ...r) => (f === at ? ts.createSourceFile(f, text, l) : read(f, l, ...r));
  const said = ts.getPreEmitDiagnostics(ts.createProgram([at], o, host)).map((d) => ts.flattenDiagnosticMessageText(d.messageText, ' ').slice(0, 300) + (d.start !== undefined ? ` … ${text.slice(Math.max(0, d.start - 40), d.start + 60)}` : ''));
  check(`T1 ${good.length} recorded answers: no field that types.ts does not know, none of another type`, good.every(([k]) => typeOf(k)) && said.length === 0, said.slice(0, 6));
}
console.log(`\n${passed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
