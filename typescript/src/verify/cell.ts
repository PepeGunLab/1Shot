/**
 * Just enough of TON's cells for check.ts, without a dependency. parseBoc is strict on purpose: a payload is read twice in its life, here and by the wallet, so a bag two readers could understand in two ways does
 * not pass; exactly one form is taken, the one the common libraries write.
 *
 * Made from the engine's own file by scripts/sync-check.mjs: do not edit.
 */
const K = new Uint32Array(64), H0 = new Uint32Array(8);
{
    let n = 0;
    for (let c = 2; n < 64; c++) {
        let prime = true;
        for (let d = 2; d * d <= c; d++)
            if (c % d === 0) {
                prime = false;
                break;
            }
        if (!prime)
            continue;
        const frac = (x: number): number => Math.floor((x - Math.floor(x)) * 4294967296);
        if (n < 8)
            H0[n] = frac(Math.sqrt(c));
        K[n++] = frac(Math.cbrt(c));
    }
}
export function sha256(m: Uint8Array): Uint8Array {
    const h = H0.slice(), w = new Uint32Array(64), len = m.length, total = ((len + 9 + 63) >> 6) << 6, b = new Uint8Array(total);
    b.set(m);
    b[len] = 128;
    new DataView(b.buffer).setUint32(total - 4, len * 8);
    for (let p = 0; p < total; p += 64) {
        for (let i = 0; i < 16; i++)
            w[i] = (b[p + 4 * i] << 24) | (b[p + 4 * i + 1] << 16) | (b[p + 4 * i + 2] << 8) | b[p + 4 * i + 3];
        for (let i = 16; i < 64; i++) {
            const x = w[i - 15], y = w[i - 2];
            w[i] = (w[i - 16] + ((x >>> 7 | x << 25) ^ (x >>> 18 | x << 14) ^ x >>> 3) + w[i - 7] + ((y >>> 17 | y << 15) ^ (y >>> 19 | y << 13) ^ y >>> 10)) | 0;
        }
        let [a, c, d, e, f, g, i2, j] = h;
        for (let i = 0; i < 64; i++) {
            const t1 = (j + ((f >>> 6 | f << 26) ^ (f >>> 11 | f << 21) ^ (f >>> 25 | f << 7)) + ((f & g) ^ (~f & i2)) + K[i] + w[i]) | 0;
            const t2 = (((a >>> 2 | a << 30) ^ (a >>> 13 | a << 19) ^ (a >>> 22 | a << 10)) + ((a & c) ^ (a & d) ^ (c & d))) | 0;
            j = i2;
            i2 = g;
            g = f;
            f = (e + t1) | 0;
            e = d;
            d = c;
            c = a;
            a = (t1 + t2) | 0;
        }
        h[0] += a;
        h[1] += c;
        h[2] += d;
        h[3] += e;
        h[4] += f;
        h[5] += g;
        h[6] += i2;
        h[7] += j;
    }
    const out = new Uint8Array(32), v = new DataView(out.buffer);
    h.forEach((x, i) => v.setUint32(4 * i, x));
    return out;
}
export const hex = (b: Uint8Array): string => Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
export const unhex = (s: string): Uint8Array => Uint8Array.from(s.match(/../g) ?? [], (x) => parseInt(x, 16));
const bad = (why: string): never => { throw new Error(`cell: ${why}`); };
export interface CellLike {
    hash(): Uint8Array;
    depth(): number;
}
export const known = (hash: string, depth: number): CellLike => ({ hash: () => unhex(hash), depth: () => depth });
export class Cell implements CellLike {
    private h: Uint8Array | null = null;
    private d = 0;
    constructor(readonly data: Uint8Array, readonly bits: number, readonly refs: readonly CellLike[], readonly exotic = false) { }
    private work(): Uint8Array {
        if (this.h)
            return this.h;
        const full = this.bits >> 3, bytes = (this.bits + 7) >> 3, r = this.refs.length;
        const m = new Uint8Array(2 + bytes + 34 * r);
        m[0] = r + (this.exotic ? 8 : 0);
        m[1] = full + bytes;
        m.set(this.data.subarray(0, bytes), 2);
        if (this.bits & 7)
            m[1 + bytes] = (m[1 + bytes] & (255 << (8 - (this.bits & 7)))) | (128 >> (this.bits & 7));
        let p = 2 + bytes;
        for (const x of this.refs) {
            const k = x.depth();
            this.d = Math.max(this.d, k + 1);
            m[p++] = k >> 8;
            m[p++] = k & 255;
        }
        for (const x of this.refs) {
            m.set(x.hash(), p);
            p += 32;
        }
        return (this.h = sha256(m));
    }
    hash(): Uint8Array { return this.work(); }
    depth(): number { this.work(); return this.d; }
    read(): Slice { if (this.exotic)
        bad("a library where data should be"); return new Slice(this); }
    library(): string | null { return this.exotic && this.bits === 264 && this.data[0] === 2 && !this.refs.length ? hex(this.data.subarray(1, 33)) : null; }
}
export class Slice {
    private p = 0;
    private r = 0;
    constructor(private readonly c: Cell) { }
    get left(): number { return this.c.bits - this.p; }
    get refsLeft(): number { return this.c.refs.length - this.r; }
    uint(n: number): bigint {
        if (n > this.left)
            bad("too short");
        let v = 0n;
        for (let i = 0; i < n; i++, this.p++)
            v = (v << 1n) | BigInt((this.c.data[this.p >> 3] >> (7 - (this.p & 7))) & 1);
        return v;
    }
    num(n: number): number { return Number(this.uint(n)); }
    bit(): boolean { return this.uint(1) === 1n; }
    coins(): bigint { const n = this.num(4), v = this.uint(8 * n); if (n && v >> BigInt(8 * (n - 1)) === 0n)
        bad("an amount with a leading zero"); return v; }
    addr(): string | null {
        const t = this.num(2);
        if (t === 0)
            return null;
        if (t !== 2 || this.bit())
            bad("an address of another form");
        const wc = this.num(8), h = this.uint(256);
        return `${wc === 255 ? -1 : wc}:${h.toString(16).padStart(64, "0")}`;
    }
    ref(): Cell { if (!this.refsLeft)
        bad("a reference is missing"); const c = this.c.refs[this.r++]; return c instanceof Cell ? c : bad("a cut reference"); }
    maybe(): Cell | null { return this.bit() ? this.ref() : null; }
    end(): void { if (this.left || this.refsLeft)
        bad("something is left over"); }
}
const CRC32C = new Uint32Array(256).map((_, i) => { let c = i; for (let k = 0; k < 8; k++)
    c = c & 1 ? (c >>> 1) ^ 2197175160 : c >>> 1; return c; });
const crc32c = (b: Uint8Array): number => { let c = ~0; for (const x of b)
    c = CRC32C[(c ^ x) & 255] ^ (c >>> 8); return ~c >>> 0; };
export function bytesOf(s: string): Uint8Array {
    if (!/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(s) || !s)
        bad("not base64");
    const b = Uint8Array.from(atob(s), (x) => x.charCodeAt(0));
    let t = "";
    for (const x of b)
        t += String.fromCharCode(x);
    return btoa(t) === s ? b : bad("base64 of another spelling");
}
export function parseBoc(s: string): Cell {
    const b = bytesOf(s);
    let p = 0;
    const int = (n: number): number => { let v = 0; for (let i = 0; i < n; i++) {
        if (p >= b.length)
            bad("too short");
        v = v * 256 + b[p++];
    } return v; };
    if (int(4) !== 3052313714)
        bad("no bag of cells");
    const flags = int(1), size = flags & 7, off = int(1);
    if (flags >> 3 !== 8 || size < 1 || size > 2 || off < 1 || off > 4)
        bad("another form of a bag");
    const n = int(size), roots = int(size), absent = int(size), total = int(off);
    if (roots !== 1 || absent !== 0 || int(size) !== 0 || n < 1 || n > 4096 || size !== (n < 256 ? 1 : 2))
        bad("another form of a bag");
    if (b.length !== p + total + 4 || crc32c(b.subarray(0, b.length - 4)) !== new DataView(b.buffer, b.byteOffset + b.length - 4).getUint32(0, true))
        bad("a wrong length or checksum");
    const raw: {
        data: Uint8Array;
        bits: number;
        refs: number[];
        exotic: boolean;
    }[] = [];
    for (let i = 0; i < n; i++) {
        const d1 = int(1), d2 = int(1), k = d1 & 7, bytes = (d2 + 1) >> 1;
        if (d1 & 240 || k > 4 || p + bytes > b.length)
            bad("a cell of another form");
        const data = b.slice(p, p + bytes);
        p += bytes;
        let bits = 8 * bytes;
        if (d2 & 1) {
            const last = data[bytes - 1];
            if (!(last & 127))
                bad("a cell without its end");
            let z = 0;
            while (!((last >> z) & 1))
                z++;
            bits -= z + 1;
            data[bytes - 1] = last & (last - 1);
        }
        const refs: number[] = [];
        for (let j = 0; j < k; j++) {
            const r = int(size);
            if (r <= i || r >= n)
                bad("a reference that does not go forward");
            refs.push(r);
        }
        raw.push({ data, bits, refs, exotic: (d1 & 8) !== 0 });
    }
    if (p !== b.length - 4)
        bad("a wrong length");
    const cells: Cell[] = [], used = new Set<number>([0]), seen = new Set<string>();
    for (let i = n - 1; i >= 0; i--) {
        const x = raw[i];
        for (const r of x.refs)
            used.add(r);
        cells[i] = new Cell(x.data, x.bits, x.refs.map((r) => cells[r]), x.exotic);
        const h = hex(cells[i].hash());
        if (seen.has(h))
            bad("a cell twice");
        seen.add(h);
    }
    if (used.size !== n)
        bad("a cell nobody refers to");
    return cells[0];
}
export class Bits {
    private s = "";
    private r: CellLike[] = [];
    uint(v: bigint | number, n: number): this { this.s += BigInt(v).toString(2).padStart(n, "0"); return this; }
    addr(a: string | null): this { if (a === null)
        return this.uint(0, 2); const [w, h] = a.split(":"); return this.uint(4, 3).uint(w === "-1" ? 255 : Number(w), 8).uint(BigInt("0x" + h), 256); }
    ref(c: CellLike): this { this.r.push(c); return this; }
    cell(): Cell { const n = this.s.length, t = this.s.padEnd((n + 7) >> 3 << 3, "0"); return new Cell(Uint8Array.from(t.match(/.{8}/g) ?? [], (x) => parseInt(x, 2)), n, this.r); }
}
export const addressOf = (code: CellLike, data: CellLike): string => "0:" + hex(new Bits().uint(6, 5).ref(code).ref(data).cell().hash());
export function friendly(s: string): {
    raw: string;
    bounce: boolean;
} {
    if (!/^[A-Za-z0-9_-]{48}$/.test(s) && !/^[A-Za-z0-9+/]{48}$/.test(s))
        bad("no address");
    const b = bytesOf(s.replace(/-/g, "+").replace(/_/g, "/"));
    let c = 0;
    for (let i = 0; i < 34; i++) {
        c ^= b[i] << 8;
        for (let k = 0; k < 8; k++)
            c = c & 32768 ? ((c << 1) ^ 4129) & 65535 : (c << 1) & 65535;
    }
    if ((b[34] << 8 | b[35]) !== c || (b[0] !== 17 && b[0] !== 81) || (b[1] !== 0 && b[1] !== 255))
        bad("no address of the main network");
    return { raw: `${b[1] === 255 ? -1 : 0}:${hex(b.subarray(2, 34))}`, bounce: b[0] === 17 };
}
