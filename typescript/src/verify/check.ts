/**
 * The check of a built swap: the very request a wallet is about to sign, read byte by byte, against what the person agreed to. Nothing the request's author says about it is believed: what is needed is computed
 * from the constants below or asked of the chain through `Reads`.
 *
 * Every message must be one of the shapes known here, whole: any other contract, operation, field, reference or left-over bit is a refusal. Of each swap message:
 *   where to     an exchange's own contract, an address that follows from the exchange's own rules, or a pool proven from its account: a known code, an address that follows from that code and its first state,
 *                the right coins, the coin's own wallet. A coin on its launchpad: its own contract, proven the same way and still selling
 *   what goes in the parts add up to exactly the amount agreed; the GRAM on top is enough for the exchange's work and not more than that work can need
 *   what comes   the least each part asks of the exchange stands in the message and adds up to what was agreed
 *   to whom      the result, a refund and the change go to the person's own wallet; no referral, no payload for anybody else
 *   a route      through another coin only through the pinned pools, with steps that can be filled
 *   until when   the request ends before the messages' own deadlines
 * and after them exactly the agreed fee messages. The answer carries a new request made of the checked parts alone: that one is to be signed. A failed read is a refusal.
 *
 * Made from the engine's own file by scripts/sync-check.mjs: do not edit.
 */
import { addressOf, Bits, friendly, hex, known, parseBoc, type Cell, type CellLike, type Slice } from "./cell.js";
export interface TxMessage {
    address: string;
    amount: string;
    payload?: string;
    stateInit?: string;
}
export interface TxRequest {
    validUntil: number;
    from?: string;
    network?: string;
    messages: TxMessage[];
}
export interface Ask {
    side: "buy" | "sell";
    wallet: string;
    master: string;
    amountIn: bigint;
    minOut: bigint;
    impactBps?: number;
    cutBps?: number;
    slippageBps: number;
    fees: readonly {
        to: string;
        nano: bigint;
    }[];
    maxMessages: number;
    now: number;
}
export interface Account {
    code: Cell;
    data: Cell;
    balance?: bigint;
}
export interface Reads {
    account(address: string): Promise<Account | null>;
    walletOf(master: string, owner: string): Promise<string | null>;
    held(wallet: string): Promise<bigint>;
}
export interface Leg {
    exchange: "dedust" | "stonfi" | "tonco" | "bidask" | "coffee" | "moon" | "launchpad";
    venue: string;
    pool: string | null;
    hub: string | null;
    amountIn: bigint;
    min: bigint;
    gasNano: bigint;
    queryId: bigint;
    deadline: number;
    pairs: [
        pool: string,
        a: string | null,
        b: string | null
    ][];
}
export type Checked = {
    ok: true;
    request: TxRequest;
    legs: Leg[];
    gasNano: bigint;
    accounts: string[];
} | {
    ok: false;
    why: string;
};
export const MAX_GAS = 600000000n, MAX_GAS_TWO = 800000000n;
export const CARRY: Readonly<Record<string, readonly [
    buy: number,
    sale: number
]>> = {
    "dedust-v2": [250, 250],
    "dedust-cpmm-v2": [300, 250],
    "stonfi-v1": [185, 125],
    "stonfi-v2": [310, 240],
    "tonco-v1": [200, 200],
    "tonco-v2": [200, 200],
    "bidask-dlmm": [300, 300],
    "bidask-damm": [300, 300],
    coffee: [100, 100],
    "moon-cpmm": [200, 100],
    "moon-clmm": [250, 250],
    "route-dd": [250, 250],
    "route-cpmm": [320, 240],
    "route-sf": [250, 220],
    "curve-x1000": [100, 100],
    "curve-stonks": [130, 80],
    "curve-moon": [52, 60],
    "curve-blum": [80, 100],
    "curve-topblast2": [120, 201],
    "curve-meridian": [100, 100],
};
export const CARRY_CURVES: Readonly<Record<number, readonly [
    buy: number,
    sale: number
]>> = { 42: [489, 419], 43: [329, 259], 44: [489, 419], 45: [339, 269], 46: [489, 419], 47: [339, 269], 48: [489, 419], 49: [339, 269], 50: [329, 259] };
export const CARRY_ON = 400;
const enough = (nano: bigint, carry: number): boolean => nano * 4n >= BigInt(carry) * 3000000n;
export const MAX_NOTE = 100000000n;
export const MAX_LIFE_S = 900, DEADLINE_MARGIN_S = 20;
type Asset = string | null;
const GRAM = null;
export const DEDUST_FACTORY = "0:5f0564fb5f604783db57031ce1cf668a88d4d4d6da6de4db222b4b920d6fd800", DEDUST_INIT = known("b0c7b8d5323cc9ba90fef98f9220fd86bee9382a8910b84f2926c4c9c986ebaf", 2);
export const COFFEE_FACTORY = "0:2c7f6b033dfa28fb42239d103b97f809041f63ca8e33a9f086ff520508223f41", COFFEE_INIT = known("3297d9a5883d6eff2715ee51fed15b7b687e7ae84276795e147bc7b27f5c9bbf", 1);
export const TONCO: readonly [
    router: string,
    gramWallet: string,
    venue: string
][] = [
    ["0:bffadd270a738531da7b13ba8fc403826c2586173f9ede9c316fab53bc59ac86", "0:871da9215b14902166f0ea2a16db56278d528108377f8158c5f4ccfdfdd22e17", "tonco-v1"],
    ["0:13d2708edb4bc2ea0ce9c9425b588ec42e746f0000775472776758d742cc3a28", "0:bb0fcd168f1319666bdd089c56851f97ebda7e59eb05b11b67f9fbbe86afcc41", "tonco-v2"],
];
export const STONFI_V1 = 24;
const STONFI = [
    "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",
].join("");
export const STONFI_ROUTERS: readonly {
    router: string;
    gramWallet: string;
    v1: boolean;
}[] = (() => {
    const b = Uint8Array.from(atob(STONFI), (x) => x.charCodeAt(0)), out = [];
    for (let i = 0; 64 * i < b.length; i++)
        out.push({ router: `0:${hex(b.subarray(64 * i, 64 * i + 32))}`, gramWallet: `0:${hex(b.subarray(64 * i + 32, 64 * i + 64))}`, v1: i === STONFI_V1 });
    return out;
})();
export const CPMM_CODES: ReadonlySet<string> = new Set(["5851780d2386e989b9ab956da7cec5c69a667b9e525f628dcba5eb02c1ee0367", "3997a5c1ee8923e93cf3a6a98ea3ef9482c64dd8aea2ba8365689e14d99c760d", "6045e67b617e73486aac445cfcad0dbead6d315ccc8f4aede3f2e23ad14da4b0", "87b566c019a1c6fc691dcc5042559368db755428ef8e0f45eb23ade0118c4c36", "ba1622d85268da7fa39cfc09df5c069e904899cc6522bf97d1d3443fc89d0ec6"]);
export const CPMM_CONTROLLERS: ReadonlySet<string> = new Set(["0:33664f9813e0bfd936b1333362ef5ba92dfc0b601591a5608ae8cd6f85b00eb4", "0:783e31dc981459aa84762984a03e8d75c320435c00ac5b66b3db64b3bb371c71"]);
export const MOON_FACTORY = "0:80606139fa881a29fbe515bf933bf198290b2e89538e2db2920ef00a27d8e4bc", MOON_CODE = "2d2bea0e2a772d6f2d5dcff2fb5179d2c749fba292de2173fdaa5631c2ccb7fb";
export const RANGE_FACTORY = "0:f8ba20cc2bb4f728c56571f21fa7f2c27bd787b66e8120709c1c9e2cb4d42d6f", RANGE_POOL = known("7b4a02c4b93ed3c1a48f7767944333af85ce4dff4c25ea3bf940d929ab7ba588", 7), RANGE_CODE = "2e051333c4e7739ade506e2d31c50d7742b85d98b967062f7ccd4bd57b99255d", RANGE_STEPS = [25, 50, 100, 200];
export const RANGE_BORN = [known("f459a6bec03d2418d7f33c5981c54e620ef1066b0f422cb12a723696cbf56bb1", 11), known(RANGE_CODE, 11)];
export const BIDASK_DLMM = "e5595669ca54c0c841adaeb5f5c788c95eeb5da3b5a8fe5b118fa63504b0e6d2", BIDASK_DAMM = "760f60fe228f87c709ec85690bf592904c20386f06cbe4c478faf9453eded124", BIDASK_ADMIN = "0:eb56d89bd744700820f09a546e77582b10d35785305429608c862879550cae43";
export type HubKind = "dd" | "cpmm" | "sf";
export const HUBS: Readonly<Record<string, readonly [
    kind: HubKind,
    pool: string
][]>> = {
    "0:b113a994b5024a16719f69139328eb759596c38a25f59028b146fecdc3621dfe": [["dd", "0:3e5ffca8ddfcf36c36c9ff46f31562aab51b9914845ad6c26cbde649d58a5588"], ["cpmm", "0:07e0c63511ba8fec6836c0992866fa021b80583ec106e655415cf667d14a9737"], ["sf", "0:8649cad97b5c5bc96a960ef748ea6ccff8601c01616fe995ee6893ae4aa7a6c6"]],
    "0:2dc28eaa30dc2daf489303d78a559df672e002149d1529defc1ab05639ef37f9": [["cpmm", "0:6f72ca86ee1aacc3e1d0f1b7a6218acef08fc62c34d26cd8aba3858e0bb8c01b"]],
    "0:5a0a05303a873a80708d967fe82736f4995b3bf581bbc18a1abe1fa8d48b5a9d": [["cpmm", "0:b7c0961aaa0f153431b3b0624f48082b85c4c4117d24106e4718858732e050f5"]],
};
export const SF_HUB_ROUTER = "0:92e1411ae546892f33b2c8a89ea90390d8ff4cfbb917a643b91e73f706fdb9d1";
export const SF_POOL = known("ec614ea4aaea3f7768606f1c1632b3374d3de096a1e7c4ba43c8009c487fee9d", 0), SF_LP = [known("bf13041750f2beeb688859c75689e2c18b9c90bd78e97b197aad7ad6bc520c84", 0), known("3f1bb3192caaaa1ab7ae7474de50e2e3625fe2757aed4be4f4e9c3fc85ac0b9a", 0)] as const;
export const X1000_CODES: ReadonlySet<string> = new Set(["f4ba4ebd2678dde0c750564bd22ee0876aa2f39a1e8d3aacb606ba0c39a71d9a", "1e4f8fcaabefdbbb9b397372d9f021511c272eda2b492ca2d33b817bc3251afe", "722d37be518ee0d4b6714077727ed60724bf379e8f1479c220b853d1af3cf00d"]);
export const STONKS_CODES: Readonly<Record<string, boolean>> = {
    "3353e1472a235ae3d198a9fa80b84127e18bc266ba19f18ef4aa53d18e37a165": true,
    "c6f6ff1f075b48837d4b1235c6d0782b5f0c87260a953a9e798b78994ba6d3f3": true,
    "5c1fb1799914595411a6230992d4d33be78521b376b007daae6574193a26245d": true,
    "31cb799dc835614d3fe3d02a8bacb4cb234c4823dd2880b957acb873aefc68a1": true,
    "ff78072b3afaf30cc672abb8ea6a1e438921c40d96fe335d80f28bb804918b0d": true,
    "f0171abfd935c12770f5ef9f69d7f2ae13b145aab5577bf783b575b56c53d67d": false,
};
export const STONKS_FEE_BPS = 40n;
export const STONKS_FACTORIES: readonly string[] = ["0:a35f5ca51041dc966a8da5b9acb9e661e2464cb6f75485166e2cb70043050e23", "0:d201ab3cd64593bfb9ff231fa04e0c856a7b4eeee9a3bb466d57920bb9293529", "0:7a2dd2bc7e39017be1fda2ea64507f71583a2e2b0c30bd6febf8feba922b7dd7", "0:c4731fa10df087e24b452806b3fcf57b96a225bf5477f2808f1326abf03384d3", "0:d78bc027cfe0a33144d9b1696b036b1fdc8b7362af4ee378860ce3a5cff37fc1", "0:c2f4423872be661baf01c3781c12b1b048d8d1ba6ff5d5479d2e6c8b63306e6a", "0:4a6d362bc746945cfe807fb95f9c0207ed1ce774257a3d0b7f50bb4d939ba7e5", "0:44edea31fd46bf6c07eb8076e5c9208da300f04ed15fdd75659fc8f988a18355"];
export const MOON_CURVES: ReadonlySet<string> = new Set(["bec06b36e0192e6e8e578adf4e0d735f16e02b5fc618ce2c112d9402874a9c0c", "cdbc19b62b961d933d9af555723cfbe299e77e4e26c254b61fbafe6d80c0abce"]);
export const MOON_LAUNCHER = "0:ce12dd87becea7385036d8a1d411adc111b4bb1f2d9e77ef729653f2e6793c1e", MOON_WALLET = "131028e558c8f6f5687a64629c17a241074fd19e56ac75f8538f5b3096af078a", MOON_WORK = 52000001n;
export const BLUM_CODES: ReadonlySet<string> = new Set(["03ddca0fffb09c2933451cb62dc612f8cfe5ff3e6e3d578ae98be838b4207b31", "f61ebbffad8553858172396a7456f73489f52ec5007399391d4ab7d21b7929e2"]);
export const BLUM_WALLET = "a46ef8746f4ea669c2ce9455be129b693cd1c638cb021faaac58c7df01e0a163", BLUM_WORK = 80000000n, BLUM_PURSE = "0:d961b7ee4cfcee3e8b6818230a99d405e1ffcdfa4fc93f1486e3ea106162a582";
export const BLUM_DEPLOYERS: readonly string[] = ["0:5dca1505c5fa921cfbebdfc54e2bd5afa37644ec887e328004871dac10faab6f", "0:a85cbc1c007ea5f819a432a4099e37a5cc50e89dd7fa9a44fb6b024d4c1c1263"];
export const BLUM_LISTS: Readonly<Record<string, string>> = { "0:d36f5c354c2a2116a9cd7323ebadb6c1250740c303e7f036c2a1a4947744b94f": "0:d3376d9a062f8f6bf1b20d68bcc01b955312e13b07c092580de7e6db4e4f3bfa", "0:22bf722ec5803a64612e9ce819493b8c0736e98f045b5b0d3df96b04fa2a8a28": "0:205edc9096a545d95dc5e262a56ef6335228e51a352625b3d6916ba214d769cd" };
export const BLUM_FIRST = "0196d7fcc720254282347d98d1e723de0e9d5b90918695a8ecf69af91bbb4fa0", BLUM_FIRST_WALLET = "226830546dc9ab1687dc72bc8a5edcc60210391a7c60698c4fe226618d778d68";
export const UNLOCK_GAS = 50000000n;
export const TB2_CODES: Readonly<Record<string, string>> = {
    "99079bd3dac1c4a9b100ab7928be072469f47fc832cd49d0916630069fca2cd5": "0:b3846d96ac208cfecb1c09df95c9d2765910686c7048d243fa995396a83a12d4",
    "f74a1efc3cda16369a0fd7924e016f71671fe353a136f69131e143b7b6fd6ab3": "0:4b2d89aec1952934a88dc7c8707d3468d4b78b1f1ee36184a418eb8d8a9d92b2",
    "8416d377ce911d2cebd641436931fd42186747a5b845b1089687ed416a613c05": "0:bf712ec709992ea2898cc4354114a974d61efc566a5c6498c7878d4dca2006a6",
    "f6fd8941a343661e723b5938ca3197b78c9486597b5a8c1ac361853531cd465b": "0:adb7119fdfe366fb2a3502684263555a5bef2346213efc18a6f0612c81a9221b",
    "cf94ec48f246f2990bce91194ba8a311b75c59b085e905f34833cdeb074c859a": "0:ade5ae128e9a31c4fe20b4938a56ad83c586b0ec9c0a689ad56631e4987707d3",
    "69915ae00cbb509d81e373254f3a39df3c8c82b88dda74bc29ab754863338075": "0:e4742e7ed4e4af511ee093e593033a9d356318c50a94c458b0d16be3d98dcb05",
};
export const TB2_WORK = 120000000n, MERIDIAN_CODE = "0292c5fe942e2fbffc5797f54498b92d8c125314c639e1c259e114a127714720", MERIDIAN_FACTORY = "0:7ce0a64cc2a5972597f46afedd222588e49c7e491155847d69a9cfa7255fd100", MERIDIAN_COIN = "3d1a3c1215a61a7025de54085ae5f921cad1b8f4bbab012868a188ce4130ac3d";
const BLUM_SALE = 800000000000000000n, BLUM_GOAL = 1500000000000n, E18 = 10n ** 18n, E9 = 10n ** 9n, BLUM_T2 = ((444444444444444444n * (BLUM_GOAL * E9)) / E18 * (BLUM_SALE * E9)) / E18, BLUM_T3 = (333333333333333333n * (BLUM_SALE * E9)) / E18;
export const blumHolds = (sold: bigint): bigint => { const left = (BLUM_SALE - sold) * E9; return (((sold * E9 * ((BLUM_T2 * E18) / (BLUM_T3 + left))) / E18) * E18) / (BLUM_T3 + sold * E9 + left) / E9; };
const BLUM_DUST = 1000000n;
const SUPPLIES = [10n ** 17n, 10n ** 18n, 10n ** 19n];
const STEP_TOLERANCE_BPS = 300n;
export const APART_BPS = 300;
const place = (b: Bits, a: string): Bits => { const [w, h] = a.split(":"); return b.uint(w === "-1" ? 255 : 0, 8).uint(BigInt("0x" + h), 256); };
const ddAsset = (b: Bits, a: Asset): Bits => (a === null ? b.uint(0, 4) : place(b.uint(1, 4), a));
export const dedustVault = (a: Asset): string => addressOf(DEDUST_INIT, ddAsset(new Bits().addr(DEDUST_FACTORY).uint(1, 8), a).cell());
export const dedustPool = (stable: boolean, x: Asset, y: Asset): string => addressOf(DEDUST_INIT, ddAsset(ddAsset(new Bits().addr(DEDUST_FACTORY).uint(2, 8).uint(stable ? 1 : 0, 1), x), y).cell());
export function stonfiPool(router: string, w0: string, w1: string): string {
    const h = (a: string): string => hex(new Bits().addr(a).cell().hash()), [a, b] = h(w0) >= h(w1) ? [w0, w1] : [w1, w0];
    return addressOf(SF_POOL, new Bits().uint(0, 23).uint(20, 16).uint(10, 16).ref(new Bits().addr(router).addr(a).addr(b).ref(SF_LP[0]).ref(SF_LP[1]).cell()).cell());
}
const isDedustPool = (p: string, a: Asset, b: Asset): boolean => [false, true].some((st) => dedustPool(st, a, b) === p || dedustPool(st, b, a) === p);
const cfAsset = (b: Bits, a: Asset): Bits => (a === null ? b.uint(0, 2) : place(b.uint(1, 2), a));
export const coffeeVault = (a: Asset): string => addressOf(COFFEE_INIT, cfAsset(new Bits().addr(COFFEE_FACTORY).uint(0, 2), a).cell());
export const coffeePool = (coin: string): string => addressOf(COFFEE_INIT, cfAsset(cfAsset(new Bits().addr(COFFEE_FACTORY).uint(1, 2), null), coin).uint(0, 3).uint(0, 1).cell());
const coinsIn = (b: Bits, v: bigint): Bits => { let n = 0; for (let x = v; x > 0n; x >>= 8n)
    n++; b.uint(n, 4); return n ? b.uint(v, 8 * n) : b; };
const splitAddress = (code: CellLike, data: CellLike): string => hex(new Bits().uint(646, 10).ref(code).ref(data).cell().hash()).slice(2);
const NOBODY = "0:" + "0".repeat(64);
export interface LaunchIs {
    pad: "x1000" | "stonks" | "moon" | "blum" | "topblast2" | "meridian";
    open: boolean;
    before: boolean;
    beside?: {
        coin: string;
        wallet: string;
        rest: bigint | null;
    };
}
export function madeBy(master: string, coin: Account, at: string): boolean {
    const s = coin.data.read();
    s.coins();
    s.addr();
    const about = s.ref(), wallet = s.ref();
    s.end();
    return addressOf(coin.code, new Bits().uint(0, 4).addr(at).ref(about).ref(wallet).cell()) === master;
}
export const madeOnce = (coin: Account): boolean => { const s = coin.data.read(); s.coins(); return hex(coin.code.hash()) === MERIDIAN_COIN && s.addr() === null; };
export function launchOf(master: string, a: Account): LaunchIs | null {
    const code = hex(a.code.hash()), s = a.data.read(), launcher = TB2_CODES[code];
    if (launcher !== undefined) {
        const made = s.addr(), maker = s.addr(), paid = s.addr(), salt = s.uint(64), own = s.ref().read();
        s.end();
        own.addr();
        const coin = own.addr(), again = own.addr(), at = own.ref().read();
        own.end();
        const wallet = at.addr();
        at.addr();
        at.addr();
        const now = at.ref().read(), raised = now.coins(), cap = now.coins();
        now.coins();
        now.coins();
        now.coins();
        if (made !== launcher || again !== launcher || paid !== NOBODY || coin === null || wallet === null)
            return null;
        return addressOf(a.code, new Bits().addr(made).addr(maker).addr(paid).uint(salt, 64).cell()) === master ? { pad: "topblast2", open: !now.bit() && raised < cap, before: false, beside: { coin, wallet, rest: null } } : null;
    }
    if (code === MERIDIAN_CODE) {
        const state = s.uint(8), sold = s.coins();
        s.coins();
        const wallet = s.addr(), coin = s.addr(), terms = s.ref(), fees = s.ref(), pool = s.ref(), t = terms.read();
        s.end();
        t.coins();
        const sale = t.coins(), forPool = t.coins(), who = t.ref().read();
        who.addr();
        if (who.addr() !== MERIDIAN_FACTORY || coin === null || wallet === null)
            return null;
        return addressOf(a.code, new Bits().uint(0, 20).ref(terms).ref(fees).ref(pool).cell()) === master ? { pad: "meridian", open: state === 2n && sold < sale, before: false, beside: { coin, wallet, rest: sale - sold + forPool } } : null;
    }
    if (MOON_CURVES.has(code)) {
        const factory = s.addr(), maker = s.addr(), salt = s.uint(64), state = s.uint(2), terms = s.ref().read();
        s.ref();
        s.ref();
        s.end();
        terms.ref();
        const wallet = terms.ref();
        terms.ref();
        terms.end();
        if (factory !== MOON_LAUNCHER || maker === null || hex(wallet.hash()) !== MOON_WALLET)
            return null;
        return addressOf(a.code, new Bits().addr(factory).addr(maker).uint(salt, 64).cell()) === master ? { pad: "moon", open: state === 1n, before: false } : null;
    }
    if (BLUM_CODES.has(code)) {
        const sold = s.coins(), state = s.uint(2);
        s.ref();
        const wallet = s.ref(), books = s.ref().read(), own = s.ref().read();
        s.end();
        const goal = books.coins();
        books.uint(32);
        const held = books.coins();
        books.end();
        const deployer = own.addr();
        own.addr();
        const flag = own.bit(), purse = own.addr(), fees = [own.uint(16), own.uint(16)], listing = own.coins();
        own.maybe();
        const place = own.ref().read();
        own.end();
        const router = place.addr(), till = place.addr();
        place.end();
        const asBlums = hex(wallet.hash()) === BLUM_WALLET && goal === BLUM_GOAL && deployer !== null && BLUM_DEPLOYERS.includes(deployer) && !flag && purse === BLUM_PURSE && fees.every((f) => f === 100n) && listing === 50000000000n && router !== null && BLUM_LISTS[router] === till;
        if (state !== 0n)
            return asBlums ? { pad: "blum", open: false, before: false } : null;
        const due = sold <= BLUM_SALE ? blumHolds(sold) : -1n;
        return asBlums && due >= 0n && held >= due && held - due <= BLUM_DUST && a.balance !== undefined && a.balance >= held ? { pad: "blum", open: sold < BLUM_SALE, before: false } : null;
    }
    if (X1000_CODES.has(code)) {
        const cfg = s.ref(), terms = s.refsLeft ? s.ref() : null, made = s.bit(), moved = s.bit(), fee = s.uint(16), over = s.bit(), vCoins = s.coins(), vGram = s.coins(), sale = s.coins();
        s.coins();
        const sold = s.coins(), supply = s.coins();
        s.coins();
        if (terms)
            s.coins();
        const share = terms ? s.uint(16) : 0n;
        s.end();
        const born = SUPPLIES.find((x) => x >= supply) ?? supply, first = coinsIn(coinsIn(coinsIn(new Bits().uint(0, 2).uint(fee, 16).uint(0, 1), vCoins), vGram), sale).uint(0, 8);
        coinsIn(first, born).uint(0, terms ? 8 : 4);
        if (terms)
            first.uint(share, 16);
        first.ref(cfg);
        if (terms)
            first.ref(terms);
        return splitAddress(a.code, first.cell()) === master.slice(4) && master.startsWith("0:") ? { pad: "x1000", open: made && !moved && !over && sold < sale, before: false } : null;
    }
    const before = STONKS_CODES[code];
    if (before === undefined)
        return null;
    s.coins();
    s.addr();
    s.bit();
    const about = s.ref(), wallet = s.ref();
    if (!STONKS_FACTORIES.some((f) => addressOf(a.code, coinsIn(new Bits(), SUPPLIES[0]).addr(f).uint(0, 1).ref(about).ref(wallet).cell()) === master))
        return null;
    const l = s.refsLeft ? s.ref().read() : null, sells = l !== null && l.bit(), goal = l?.coins() ?? 0n, raised = l?.coins() ?? 0n;
    return { pad: "stonks", open: sells && raised < goal, before };
}
class No extends Error {
}
const no = (why: string): never => { throw new No(why); };
const need = (ok: boolean, why: string): void => { if (!ok)
    no(why); };
export function lookUp(root: Cell, key: string): Slice | null {
    let k = BigInt("0x" + key).toString(2).padStart(4 * key.length, "0"), c = root;
    for (;;) {
        const s = c.read(), width = k.length.toString(2).length;
        let label = "";
        if (!s.bit()) {
            let n = 0;
            while (s.bit())
                n++;
            label = n ? s.uint(n).toString(2).padStart(n, "0") : "";
        }
        else if (!s.bit()) {
            const n = s.num(width);
            label = n ? s.uint(n).toString(2).padStart(n, "0") : "";
        }
        else {
            const b = s.bit() ? "1" : "0";
            label = b.repeat(s.num(width));
        }
        if (!k.startsWith(label))
            return null;
        k = k.slice(label.length);
        if (!k)
            return s;
        const l = s.ref(), r = s.ref();
        c = k[0] === "0" ? l : r;
        k = k.slice(1);
    }
}
interface Step {
    pool: string;
    min: bigint;
}
interface Shape {
    exchange: Leg["exchange"];
    venue: string;
    pool: string | null;
    amountIn: bigint;
    min: bigint;
    queryId: bigint;
    deadline: number;
    hub?: {
        coin: string;
        kind: HubKind;
        gramPool: string;
        coinPool: string;
        min: bigint;
        router?: string;
    };
    runs: string[];
    fwd?: bigint;
    carry?: readonly [
        number,
        number
    ];
    along?: bigint;
}
export interface UnlockAsk {
    wallet: string;
    master: string;
    now: number;
}
export async function blumLock(ask: Pick<UnlockAsk, "wallet" | "master">, reads: Pick<Reads, "account" | "walletOf">): Promise<{
    at: string;
    op: bigint;
} | null> {
    const m = await reads.account(ask.master), code = m ? hex(m.code.hash()) : "", first = code === BLUM_FIRST;
    if (!m || (!first && !BLUM_CODES.has(code)))
        return null;
    const s = m.data.read();
    s.coins();
    let listed: boolean;
    if (first) {
        s.addr();
        s.ref();
        s.ref();
        s.uint(32);
        s.coins();
        s.coins();
        s.addr();
        const t = s.ref().read();
        t.coins();
        t.coins();
        t.addr();
        t.addr();
        t.uint(32);
        listed = !t.bit();
    }
    else
        listed = s.uint(2) === 2n;
    if (!listed)
        return null;
    const at = await reads.walletOf(ask.master, ask.wallet), w = at === null ? null : await reads.account(at);
    if (at === null || !w || hex(w.code.hash()) !== (first ? BLUM_FIRST_WALLET : BLUM_WALLET))
        return null;
    const x = w.data.read(), state = first ? x.uint(4) : 0n, held = x.coins(), owner = x.addr(), coin = x.addr(), open = first ? state === 1n : x.bit();
    x.end();
    need(owner === ask.wallet && coin === ask.master, "not the visitor's own wallet of the coin");
    return !open && held > 0n ? { at, op: first ? 0x9d65e47an : 0xf0fd50bbn } : null;
}
export type CheckedUnlock = {
    ok: true;
    request: TxRequest;
    at: string;
    gasNano: bigint;
    queryId: bigint;
} | {
    ok: false;
    why: string;
};
export async function checkUnlock(q: TxRequest, ask: UnlockAsk, reads: Pick<Reads, "account" | "walletOf">): Promise<CheckedUnlock> {
    try {
        const RAW = /^0:[0-9a-f]{64}$/;
        need(RAW.test(ask.wallet) && RAW.test(ask.master) && ask.wallet !== ask.master, "asked wrongly");
        need(typeof q === "object" && q !== null && Object.keys(q).every((k) => ["validUntil", "from", "network", "messages"].includes(k)) && Array.isArray(q.messages), "an unknown field");
        need(q.from === undefined || q.from === ask.wallet, "another wallet");
        need(q.network === "-239", "another network");
        need(Number.isSafeInteger(q.validUntil) && q.validUntil > ask.now && q.validUntil <= ask.now + MAX_LIFE_S, "the time it is valid");
        need(q.messages.length === 1, "the number of messages");
        const m = q.messages[0];
        need(typeof m === "object" && m !== null && Object.keys(m).every((k) => ["address", "amount", "payload"].includes(k)) && typeof m.address === "string" && typeof m.payload === "string", "a message of another form");
        const lock = await blumLock(ask, reads) ?? no("there is nothing to unlock"), to = friendly(m.address), s = parseBoc(m.payload!).read();
        need(to.raw === lock.at && to.bounce, "not the visitor's own wallet of the coin");
        need(m.amount === UNLOCK_GAS.toString(), "another amount");
        need(s.uint(32) === lock.op, "an unknown operation");
        const queryId = s.uint(64);
        s.end();
        return { ok: true, request: { validUntil: q.validUntil, from: ask.wallet, network: "-239", messages: [{ address: m.address, amount: m.amount, payload: m.payload! }] }, at: lock.at, gasNano: UNLOCK_GAS, queryId };
    }
    catch (e) {
        return { ok: false, why: e instanceof No ? e.message : `could not be checked: ${String((e as Error)?.message ?? e).slice(0, 80)}` };
    }
}
export async function checkBuild(q: TxRequest, ask: Ask, reads: Reads): Promise<Checked> {
    try {
        return await check(q, ask, reads);
    }
    catch (e) {
        return { ok: false, why: e instanceof No ? e.message : `could not be checked: ${String((e as Error)?.message ?? e).slice(0, 80)}` };
    }
}
async function check(q: TxRequest, ask: Ask, reads: Reads): Promise<Checked> {
    const { wallet, master } = ask, buy = ask.side === "buy", slip = BigInt(ask.slippageBps);
    const RAW = /^0:[0-9a-f]{64}$/;
    need([wallet, master.replace(/^-1:/, "0:"), ...ask.fees.map((f) => f.to)].every((a) => RAW.test(a)) && wallet !== master && ask.amountIn > 0n && ask.minOut > 0n && slip >= 1n && slip <= 10000n && Number.isInteger(ask.cutBps ?? 0) && (ask.cutBps ?? 0) >= 0 && (ask.cutBps ?? 0) < 10000 && Number.isInteger(ask.impactBps ?? 0) && (ask.impactBps ?? 0) >= 0 && (ask.impactBps ?? 0) <= 10000 && ask.fees.every((f) => f.nano > 0n && f.to !== wallet), "asked wrongly");
    need(Object.keys(q).every((k) => ["validUntil", "from", "network", "messages"].includes(k)) && Array.isArray(q.messages), "an unknown field");
    need(q.from === undefined || q.from === wallet, "another wallet");
    need(q.network === "-239", "another network");
    need(Number.isSafeInteger(q.validUntil) && q.validUntil > ask.now && q.validUntil <= ask.now + MAX_LIFE_S, "the time it is valid");
    const feeCount = ask.fees.length;
    need(q.messages.length > feeCount && q.messages.length <= Math.min(ask.maxMessages, 16), "the number of messages");
    const accounts = new Map<string, Promise<Account | null>>(), wallets = new Map<string, Promise<string | null>>();
    const accountOf = async (a: string): Promise<Account> => { let p = accounts.get(a); if (!p)
        accounts.set(a, (p = reads.account(a))); return (await p) ?? no("a contract that is not there"); };
    const walletOf = async (coin: string, owner: string): Promise<string> => { const k = `${coin}|${owner}`; let p = wallets.get(k); if (!p)
        wallets.set(k, (p = reads.walletOf(coin, owner))); const w = await p; return w !== null && RAW.test(w) ? w : no("the coin does not name its wallet"); };
    const me = (a: string | null): void => need(a === wallet, "somebody else would be paid");
    const none = (x: unknown): void => need(x === null, "a referral or a payload of its own");
    async function cpmm(p: string): Promise<{
        x: Asset;
        y: Asset;
        rx: bigint;
        ry: bigint;
        feeBps: bigint;
    }> {
        const a = await accountOf(p);
        need(CPMM_CODES.has(hex(a.code.hash())), "an unknown pool code");
        const s = a.data.read(), cfg = s.ref();
        s.ref();
        const extra = s.ref().read(), controller = extra.addr(), dict = extra.maybe();
        need(controller !== null && CPMM_CONTROLLERS.has(controller), "a pool under an unknown controller");
        const zeros = (n: number): Bits => new Bits().uint(0, n);
        const first = new Bits().ref(cfg).ref(zeros(26).cell()).ref(new Bits().addr(controller).uint(0, 3).cell()).uint(0, 17).cell();
        need(addressOf(a.code, first) === p, "a pool at an address of its own making");
        s.maybe();
        need(s.num(2) === 2 && (s.bit(), s.bit()), "a pool that does not trade");
        s.coins();
        const rx = s.coins(), ry = s.coins(), c = cfg.read(), x = c.addr(), y = c.addr();
        c.addr();
        const feeBps = c.uint(16);
        for (const coin of [x, y])
            if (coin !== null) {
                const w = dict && lookUp(dict, coin.split(":")[1]);
                need(!!w && w.addr() === (await walletOf(coin, p)), "a pool with a wallet that is not the coin's");
            }
        return { x, y, rx, ry, feeBps };
    }
    const pair = (p: {
        x: Asset;
        y: Asset;
    }, a: Asset, b: Asset): boolean => (p.x === a && p.y === b) || (p.x === b && p.y === a);
    async function moon(p: string): Promise<void> {
        const a = await accountOf(p);
        need(hex(a.code.hash()) === MOON_CODE, "an unknown pool code");
        const s = a.data.read(), factory = s.addr(), gramWallet = s.addr(), coinWallet = s.addr(), fee = s.num(8);
        s.uint(8);
        s.coins();
        s.ref();
        s.ref();
        s.ref();
        const masters = s.ref(), m = masters.read();
        need(factory === MOON_FACTORY && gramWallet === null && m.addr() === null && m.addr() === master, "a pool of other coins");
        const at = (f: number): boolean => addressOf(a.code, new Bits().addr(MOON_FACTORY).ref(masters).uint(f, 8).cell()) === p;
        need(at(fee) || Array.from({ length: 256 }, (_, f) => f).some(at), "a pool at an address of its own making");
        need(coinWallet === (await walletOf(master, p)), "a pool with a wallet that is not the coin's");
    }
    async function bidask(p: string, damm: boolean): Promise<void> {
        const a = await accountOf(p);
        need(hex(a.code.hash()) === (damm ? BIDASK_DAMM : BIDASK_DLMM), "an unknown pool code");
        const s = a.data.read();
        need(s.num(16) === (damm ? 0 : 1), "a pool that does not trade");
        const claimed = s.coins(), r = s.ref().read();
        need(r.addr() === BIDASK_ADMIN, "a pool under an unknown controller");
        if (!damm) {
            r.uint(16);
            r.uint(96);
            r.uint(32);
            r.uint(32);
            r.uint(16);
        }
        const w = r.addr() ?? no("a pool of other coins");
        need(r.addr() === "0:" + "0".repeat(64) && w === (await walletOf(master, p)), "a pool of other coins");
        need((await reads.held(w)) >= claimed, "a pool that holds less than it says");
    }
    async function range(p: string): Promise<void> {
        const a = await accountOf(p);
        need(hex(a.code.hash()) === RANGE_CODE, "an unknown pool code");
        const s = a.data.read(), of = s.addr(), n = s.uint(16), gramWallet = s.addr(), coinWallet = s.addr();
        need(gramWallet === null && RANGE_STEPS.some((x) => addressOf(RANGE_POOL, new Bits().addr(RANGE_FACTORY).addr(null).addr(master).uint(x, 16).cell()) === of), "a pool of other coins");
        need(RANGE_BORN.some((c) => addressOf(c, new Bits().addr(of).uint(n, 16).cell()) === p), "a pool at an address of its own making");
        need(coinWallet === (await walletOf(master, p)), "a pool with a wallet that is not the coin's");
    }
    interface Sides {
        rIn: bigint;
        rOut: bigint;
        feeBps: bigint;
    }
    async function sides(kind: HubKind, p: string, pays: Asset, gets: Asset, router: string): Promise<Sides> {
        if (kind === "cpmm") {
            const g = await cpmm(p);
            need(pair(g, pays, gets), "a pool of other coins");
            return g.x === pays ? { rIn: g.rx, rOut: g.ry, feeBps: g.feeBps } : { rIn: g.ry, rOut: g.rx, feeBps: g.feeBps };
        }
        const a = await accountOf(p), s = a.data.read();
        if (kind === "dd") {
            const t = s.ref().read();
            need(t.addr() === DEDUST_FACTORY, "an unknown pool code");
            t.uint(8);
            need(!t.bit(), "an unknown kind of pool");
            const first = t.uint(4) === 0n ? GRAM : `${t.uint(8) === 255n ? -1 : 0}:${t.uint(256).toString(16).padStart(64, "0")}`, feeBps = (s.uint(16), s.uint(16));
            s.coins();
            const r0 = s.coins(), r1 = s.coins();
            return pays === first ? { rIn: r0, rOut: r1, feeBps } : { rIn: r1, rOut: r0, feeBps };
        }
        need(hex(a.code.hash()) === hex(SF_POOL.hash()), "an unknown pool code");
        need(!s.bit(), "a pool that does not trade");
        const r0 = s.coins(), r1 = s.coins();
        s.coins();
        s.coins();
        s.coins();
        s.addr();
        const feeBps = s.uint(16) + s.uint(16), t = s.ref().read();
        s.end();
        need(t.addr() === router, "a pool of another router");
        const w0 = t.addr(), w1 = t.addr(), side = async (c: Asset): Promise<string> => (c === null ? STONFI_ROUTERS.find((x) => x.router === router)!.gramWallet : walletOf(c, router)), wi = await side(pays), wo = await side(gets);
        need((w0 === wi && w1 === wo) || (w0 === wo && w1 === wi), "a pool of other coins");
        return w0 === wi ? { rIn: r0, rOut: r1, feeBps } : { rIn: r1, rOut: r0, feeBps };
    }
    const gives = (x: Sides, amountIn: bigint): bigint => { const paid = amountIn * (10000n - x.feeBps); return x.rIn > 0n && x.rOut > 0n ? (x.rOut * paid) / (x.rIn * 10000n + paid) : 0n; };
    function stepsOk(amountIn: bigint, first: Sides, min1: bigint, second: Sides, min2: bigint): void {
        const left = 10000n - slip - STEP_TOLERANCE_BPS;
        need(min1 > 0n && (left <= 0n || min1 * 10000n >= gives(first, amountIn) * left), "the first step of the route could give far less than now");
        need(left <= 0n || gives(second, min1) * 10000n >= min2 * left, "the route could not arrive with what its first step may give");
    }
    function dedustSteps(s: Slice, sale: boolean): {
        steps: Step[];
        deadline: number;
    } {
        const pool = s.addr() ?? no("no pool"), kind = s.bit(), min = s.coins(), next = s.maybe(), p = s.ref().read(), steps: Step[] = [{ pool, min }];
        if (next) {
            const n = next.read(), p2 = n.addr() ?? no("no pool");
            need(!n.bit(), "an unknown kind of step");
            steps.push({ pool: p2, min: n.coins() });
            none(n.maybe());
            n.end();
        }
        need(!kind || (sale && !next), "an unknown kind of step");
        const deadline = p.num(32), to = p.addr();
        if (to !== null || next)
            me(to);
        none(p.addr());
        none(p.maybe());
        none(p.maybe());
        p.end();
        s.end();
        return { steps, deadline };
    }
    function dedustShape(steps: Step[], amountIn: bigint, queryId: bigint, deadline: number, vault: string): Shape {
        const base = { exchange: "dedust" as const, amountIn, queryId, deadline, min: steps[steps.length - 1].min };
        if (steps.length === 1) {
            need(isDedustPool(steps[0].pool, GRAM, master), "a pool of other coins");
            return { ...base, venue: "dedust-v2", pool: steps[0].pool, runs: [vault, steps[0].pool] };
        }
        const [gramSide, coinSide] = buy ? steps : [steps[1], steps[0]];
        const hub = Object.entries(HUBS).find(([c, l]) => c !== master && l.some(([k, p]) => k === "dd" && p === gramSide.pool)) ?? no("a route through an unknown coin");
        need(isDedustPool(coinSide.pool, hub[0], master), "a pool of other coins");
        return { ...base, venue: "route", pool: steps[0].pool, hub: { coin: hub[0], kind: "dd", gramPool: gramSide.pool, coinPool: coinSide.pool, min: steps[0].min }, runs: [vault, gramSide.pool, coinSide.pool] };
    }
    function coffeeShape(s: Slice, amountIn: bigint, queryId: bigint, vault: string): Shape {
        const pool = coffeePool(master);
        need("0:" + s.uint(256).toString(16).padStart(64, "0") === pool, "a pool of other coins");
        const min = s.coins();
        none(s.maybe());
        const p = s.ref().read(), deadline = p.num(32);
        me(p.addr());
        none(p.addr());
        none(p.maybe());
        p.end();
        s.end();
        return { exchange: "coffee", venue: "coffee", pool, amountIn, min, queryId, deadline, runs: [vault, pool] };
    }
    function stonfi1Shape(s: Slice, out: string, amountIn: bigint, queryId: bigint, router: string): Shape {
        need(s.uint(32) === 0x25938561n, "an unknown operation");
        need(s.addr() === out, "another coin would come out");
        const min = s.coins();
        me(s.addr());
        need(!s.bit(), "a referral or a payload of its own");
        s.end();
        return { exchange: "stonfi", venue: "stonfi-v1", pool: null, amountIn, min, queryId, deadline: 0, runs: [router] };
    }
    function sf2(s: Slice): {
        ask: string | null;
        deadline: number;
        min: bigint;
        to: string | null;
        next: Cell | null;
        along: bigint;
        back: bigint;
    } {
        need(s.uint(32) === 0x6664de2an, "an unknown operation");
        const ask = s.addr();
        me(s.addr());
        me(s.addr());
        const deadline = s.num(64), t = s.ref().read(), min = t.coins(), to = t.addr(), along = t.coins(), next = t.maybe(), back = t.coins();
        none(t.maybe());
        t.uint(16);
        none(t.addr());
        t.end();
        s.end();
        return { ask, deadline, min, to, next, along, back };
    }
    async function stonfi2Shape(s: Slice, amountIn: bigint, queryId: bigint, r: {
        router: string;
        gramWallet: string;
    }): Promise<Shape> {
        const x = sf2(s), base = { exchange: "stonfi" as const, amountIn, queryId };
        if (!x.next) {
            need(x.ask === (buy ? await walletOf(master, r.router) : r.gramWallet), "another coin would come out");
            me(x.to);
            need(x.along === 0n && x.back === 0n, "a referral or a payload of its own");
            return { ...base, venue: "stonfi-v2", pool: null, min: x.min, deadline: x.deadline, runs: [r.router], carry: CARRY_CURVES[STONFI_ROUTERS.findIndex((q) => q.router === r.router)] };
        }
        const hub = Object.entries(HUBS).flatMap(([c, l]) => l.filter(([k]) => k === "sf").map(([, p]) => [c, p] as const)).find(([c]) => c !== master) ?? no("a route through an unknown coin");
        const y = sf2(x.next.read()), far = STONFI_ROUTERS.find((q) => !q.v1 && q.router === (buy ? x.to : r.router)), pin = STONFI_ROUTERS.find((q) => q.router === SF_HUB_ROUTER)!;
        need(!!far && (buy ? r.router : x.to) === SF_HUB_ROUTER, "a route through an unknown pool");
        const midHere = await walletOf(hub[0], far!.router), coinHere = await walletOf(master, far!.router);
        need(x.ask === (buy ? await walletOf(hub[0], SF_HUB_ROUTER) : midHere) && y.ask === (buy ? coinHere : pin.gramWallet), "another coin would come out");
        me(y.to);
        none(y.next);
        need(x.along <= MAX_GAS && x.back <= MAX_NOTE && y.along <= MAX_NOTE && y.back <= MAX_NOTE, "an amount that does not add up");
        need(enough(x.along, CARRY_ON), "too little GRAM for the exchange's work");
        const coinPool = stonfiPool(far!.router, midHere, coinHere);
        return { ...base, venue: "route", pool: buy ? hub[1] : coinPool, min: y.min, deadline: Math.min(x.deadline, y.deadline), hub: { coin: hub[0], kind: "sf", gramPool: hub[1], coinPool, min: x.min, router: far!.router }, runs: [r.router, buy ? far!.router : SF_HUB_ROUTER, hub[1], coinPool], along: x.along };
    }
    function toncoShape(s: Slice, venue: string, out: string, amountIn: bigint, queryId: bigint, router: string): Shape {
        need(s.uint(32) === 0xa7fb58f8n, "an unknown operation");
        need(s.addr() === out, "another coin would come out");
        s.uint(160);
        const min = s.coins();
        me(s.addr());
        const m = s.maybe();
        if (m) {
            const t = m.read();
            me(t.addr());
            need(t.coins() === 0n, "a payload of its own");
            none(t.maybe());
            need(t.coins() === 0n, "a payload of its own");
            none(t.maybe());
            me(t.addr());
            t.end();
        }
        if (venue === "tonco-v2")
            need(!s.bit(), "a referral or a payload of its own");
        else
            none(m);
        s.end();
        return { exchange: "tonco", venue, pool: null, amountIn, min, queryId, deadline: 0, runs: [router] };
    }
    async function cpmmShape(s: Slice, at: string, amountIn: bigint, queryId: bigint): Promise<Shape> {
        const w = s.ref().read(), o = s.ref().read();
        s.end();
        for (let i = 0; i < 2; i++) {
            me(o.addr());
            o.coins();
            none(o.maybe());
            need(!o.bit(), "a payload of its own");
        }
        me(o.addr());
        o.end();
        need(w.uint(32) === 0xc442500fn, "an unknown operation");
        const min = w.coins(), deadline = w.num(40), next = w.maybe();
        need(!w.bit() && !w.bit(), "a referral or a payload of its own");
        w.end();
        const base = { exchange: "dedust" as const, amountIn, queryId };
        const here = await cpmm(at);
        if (!next) {
            need(pair(here, GRAM, master), "a pool of other coins");
            return { ...base, venue: "dedust-cpmm-v2", pool: at, min, deadline, runs: [at] };
        }
        const n = next.read(), then = n.addr() ?? no("no pool"), min2 = n.coins(), deadline2 = n.num(40);
        none(n.maybe());
        n.end();
        const [gramPool, coinPool] = buy ? [at, then] : [then, at];
        const hub = Object.entries(HUBS).find(([c, l]) => c !== master && l.some(([k, p]) => k === "cpmm" && p === gramPool)) ?? no("a route through an unknown coin");
        const other = await cpmm(then), [g, c] = buy ? [here, other] : [other, here];
        need(pair(g, GRAM, hub[0]) && pair(c, hub[0], master), "a pool of other coins");
        return { ...base, venue: "route", pool: at, min: min2, deadline: Math.min(deadline, deadline2), hub: { coin: hub[0], kind: "cpmm", gramPool, coinPool, min }, runs: [at, then] };
    }
    async function moonShape(s: Slice, at: string, amountIn: bigint, queryId: bigint): Promise<Shape> {
        me(s.addr());
        const min = s.coins();
        none(s.maybe());
        none(s.maybe());
        s.end();
        await moon(at);
        return { exchange: "moon", venue: "moon-cpmm", pool: at, amountIn, min, queryId, deadline: 0, runs: [at] };
    }
    async function rangeShape(s: Slice, at: string, amountIn: bigint, queryId: bigint): Promise<Shape> {
        me(s.addr());
        s.uint(256);
        const min = s.coins();
        none(s.maybe());
        none(s.maybe());
        s.end();
        await range(at);
        return { exchange: "moon", venue: "moon-clmm", pool: at, amountIn, min, queryId, deadline: 0, runs: [at] };
    }
    async function bidaskShape(s: Slice, damm: boolean, at: string, amountIn: bigint, queryId: bigint): Promise<Shape> {
        me(s.addr());
        if (!damm)
            need(!s.bit(), "a part of it could be left behind");
        const min = s.coins();
        if (damm)
            me(s.addr());
        need(s.coins() === 0n, "an unknown kind of swap");
        if (damm)
            none(s.maybe());
        else {
            const x = (s.maybe() ?? no("no refund address")).read();
            me(x.addr());
            none(x.addr());
            x.end();
        }
        none(s.maybe());
        none(s.maybe());
        s.end();
        await bidask(at, damm);
        return { exchange: "bidask", venue: damm ? "bidask-damm" : "bidask-dlmm", pool: at, amountIn, min, queryId, deadline: 0, runs: [at] };
    }
    const LAUNCH_OPS = { x1000: [0x94826557n, 0xb7459e2cn], stonks: [0xcc1a97aen, 0xcc1a97afn], moon: [0x29d1f1c1n, 0x595f07bcn], blum: [0xaf750d34n, 0x742b36d8n] } as const, LAUNCH_SALES: readonly bigint[] = Object.values(LAUNCH_OPS).map((x) => x[1]);
    async function launched(op: bigint, s: Slice, queryId: bigint, to: string, value: bigint): Promise<Shape> {
        const l = launchOf(master, await accountOf(master));
        if (!l || l.pad === "topblast2" || l.pad === "meridian")
            return no("not a launch of this launchpad's own making");
        need(l.open, "the launch is over");
        need(op === LAUNCH_OPS[l.pad][buy ? 0 : 1], "an unknown operation");
        const kept = l.pad === "moon" ? MOON_WORK : l.pad === "blum" ? BLUM_WORK : 0n, amountIn = buy && kept ? value - kept : s.coins();
        let field: bigint;
        if (l.pad === "moon" && !buy) {
            me(s.addr());
            const word = (s.maybe() ?? no("a burn, not a sale")).read();
            need(word.uint(32) === 0xb97a94b7n, "a burn, not a sale");
            field = word.coins();
            word.end();
        }
        else {
            if (l.pad === "stonks" && !buy)
                me(s.addr());
            field = s.coins();
            if (l.pad === "x1000") {
                me(s.addr());
                need(s.uint(2) === 0n, "a referral or a payload of its own");
            }
            if (l.pad === "blum") {
                if (buy)
                    me(s.addr());
                none(s.maybe());
            }
        }
        s.end();
        return { exchange: "launchpad", venue: `curve-${l.pad}`, pool: null, amountIn, min: l.before && !buy ? field - (field * STONKS_FEE_BPS) / 10000n : field, queryId, deadline: 0, runs: buy ? [master] : [to, master] };
    }
    async function beside(op: bigint, s: Slice, queryId: bigint, at: string, paid: bigint): Promise<Shape> {
        const tb = op === 0x42555921n || op === 0x53454c4cn, [l, own, coin] = await Promise.all([accountOf(at).then((a) => launchOf(at, a)), walletOf(master, at), accountOf(master)]), b = l?.beside;
        if (!l || !b || l.pad !== (tb ? "topblast2" : "meridian") || b.coin !== master || b.wallet !== own)
            return no("not a launch of this launchpad's own making");
        need(tb ? madeBy(master, coin, at) : madeOnce(coin) && (await reads.held(own)) >= b.rest!, "a launch that is not this coin's");
        need(l.open, "the launch is over");
        need(op === (tb ? (buy ? 0x42555921n : 0x53454c4cn) : buy ? 0x19a8dab7n : 0x5e11da7an), "an unknown operation");
        if (tb && !buy)
            need(s.uint(64) === queryId, "another number in it");
        const amountIn = !buy ? paid : tb ? paid - TB2_WORK : s.coins(), min = s.coins();
        if (!tb) {
            me(s.addr());
            none(s.maybe());
            none(s.maybe());
        }
        s.end();
        return { exchange: "launchpad", venue: `curve-${l.pad}`, pool: null, amountIn, min, queryId, deadline: 0, runs: [at, master] };
    }
    async function bought(to: string, value: bigint, body: Cell): Promise<Shape> {
        const s = body.read(), op = s.uint(32), queryId = s.uint(64);
        if (to === master)
            return launched(op, s, queryId, to, value);
        if (op === 0x42555921n || op === 0x19a8dab7n)
            return beside(op, s, queryId, to, value);
        if (to === dedustVault(GRAM)) {
            need(op === 0xea06185dn, "an unknown operation");
            const a = s.coins(), d = dedustSteps(s, false);
            return dedustShape(d.steps, a, queryId, d.deadline, to);
        }
        if (to === coffeeVault(GRAM)) {
            need(op === 0xc0ffee00n, "an unknown operation");
            return coffeeShape(s, s.coins(), queryId, to);
        }
        const st = STONFI_ROUTERS.find((r) => r.gramWallet === to), tc = TONCO.find((r) => r[1] === to);
        if (st?.v1) {
            need(op === 0x0f8a7ea5n, "an unknown operation");
            const a = s.coins();
            need(s.addr() === st.router, "another destination");
            none(s.addr());
            none(s.maybe());
            s.coins();
            need(s.bit(), "no payload");
            const p = s.ref();
            s.end();
            return stonfi1Shape(p.read(), await walletOf(master, st.router), a, queryId, st.router);
        }
        if (st || tc) {
            need(op === 0x01f3835dn, "an unknown operation");
            const a = s.coins();
            me(s.addr());
            need(s.bit(), "no payload");
            const p = s.ref();
            s.end();
            return st ? stonfi2Shape(p.read(), a, queryId, st) : toncoShape(p.read(), tc![2], await walletOf(master, tc![0]), a, queryId, tc![0]);
        }
        const a = s.coins();
        if (op === 0xa5a7cbf8n)
            return cpmmShape(s, to, a, queryId);
        if (op === 0xfa45056bn)
            return moonShape(s, to, a, queryId);
        if (op === 0xd151210fn)
            return rangeShape(s, to, a, queryId);
        if (op === 0xc09da84en || op === 0xdd79732cn)
            return bidaskShape(s, op === 0xdd79732cn, to, a, queryId);
        return no("an unknown destination");
    }
    async function sold(to: string, value: bigint, body: Cell): Promise<Shape> {
        need(to === (await walletOf(master, wallet)), "not the visitor's own wallet of the coin");
        const s = body.read(), op0 = s.uint(32);
        if (LAUNCH_SALES.includes(op0))
            return { ...(await launched(op0, s, s.uint(64), to, value)), fwd: value };
        need(op0 === 0x0f8a7ea5n, "an unknown operation");
        const queryId = s.uint(64), a = s.coins(), dest = s.addr() ?? no("no destination");
        me(s.addr());
        none(s.maybe());
        const fwd = s.coins();
        need(fwd < value, "more GRAM forwarded than sent");
        need(s.bit(), "no payload");
        const p = s.ref().read();
        s.end();
        const st = STONFI_ROUTERS.find((r) => r.router === dest), tc = TONCO.find((r) => r[0] === dest);
        let x: Shape;
        if (st)
            x = st.v1 ? stonfi1Shape(p, st.gramWallet, a, queryId, dest) : await stonfi2Shape(p, a, queryId, st);
        else if (tc)
            x = toncoShape(p, tc[2], tc[1], a, queryId, dest);
        else {
            const op = p.uint(32);
            if (dest === dedustVault(master)) {
                need(op === 0xe3a0d482n, "an unknown operation");
                const d = dedustSteps(p, true);
                x = dedustShape(d.steps, a, queryId, d.deadline, dest);
            }
            else if (dest === coffeeVault(master)) {
                need(op === 0xc0ffee10n, "an unknown operation");
                x = coffeeShape(p, a, queryId, dest);
            }
            else if (op === 0x53454c4cn || op === 0x5e11da7an)
                x = await beside(op, p, queryId, dest, a);
            else if (op === 0xcbc33949n)
                x = await cpmmShape(p, dest, a, queryId);
            else if (op === 0xfa45056bn)
                x = await moonShape(p, dest, a, queryId);
            else if (op === 0xd151210fn)
                x = await rangeShape(p, dest, a, queryId);
            else if (op === 0xc09da84en || op === 0xdd79732cn)
                x = await bidaskShape(p, op === 0xdd79732cn, dest, a, queryId);
            else
                x = no("an unknown destination");
        }
        return { ...x, runs: [to, ...x.runs], fwd };
    }
    const out: TxMessage[] = [], legs: Leg[] = [], runs = new Set<string>();
    const nano = (m: TxMessage): bigint => { need(typeof m === "object" && m !== null && Object.keys(m).every((k) => ["address", "amount", "payload"].includes(k)) && typeof m.address === "string" && typeof m.amount === "string" && /^[1-9][0-9]{0,19}$/.test(m.amount), "a message of another form"); return BigInt(m.amount); };
    let sum = 0n, least = 0n, gas = 0n;
    for (const m of q.messages.slice(0, q.messages.length - feeCount)) {
        const value = nano(m), to = friendly(m.address), body = parseBoc(m.payload ?? no("a message without a payload"));
        need(to.bounce, "GRAM that would not come back from an empty address");
        const x = buy ? await bought(to.raw, value, body) : await sold(to.raw, value, body), over = buy ? value - x.amountIn : value;
        need(x.amountIn > 0n && x.min > 0n && over > 0n && over <= (x.hub?.kind === "sf" ? MAX_GAS_TWO : MAX_GAS), x.min > 0n ? "an amount that does not add up" : "no least amount");
        const carry = x.carry ?? CARRY[x.hub ? `route-${x.hub.kind}` : x.venue] ?? no("an unknown kind of swap");
        need(enough((buy ? over : x.fwd!) - (x.along ?? 0n), carry[buy ? 0 : 1]), "too little GRAM for the exchange's work");
        need(x.deadline === 0 || x.deadline >= q.validUntil + DEADLINE_MARGIN_S, "it could be signed after its own deadline");
        need(!legs.some((l) => l.queryId === x.queryId), "the same number twice");
        if (x.hub) {
            const h = x.hub, at = h.router ?? "", gram = (pays: Asset, gets: Asset): Promise<Sides> => sides(h.kind, h.gramPool, pays, gets, SF_HUB_ROUTER), coin = (pays: Asset, gets: Asset): Promise<Sides> => sides(h.kind, h.coinPool, pays, gets, at);
            const [one, two] = buy ? [await gram(GRAM, h.coin), await coin(h.coin, master)] : [await coin(master, h.coin), await gram(h.coin, GRAM)];
            stepsOk(x.amountIn, one, h.min, two, x.min);
        }
        sum += x.amountIn;
        least += x.min;
        gas += over;
        x.runs.forEach((a) => runs.add(a));
        const pairs: Leg["pairs"] = x.hub ? [[x.hub.gramPool, GRAM, x.hub.coin], [x.hub.coinPool, x.hub.coin, master]] : x.pool ? [[x.pool, GRAM, master]] : [];
        legs.push({ exchange: x.exchange, venue: x.venue, pool: x.pool, hub: x.hub?.coin ?? null, amountIn: x.amountIn, min: x.min, gasNano: over, queryId: x.queryId, deadline: x.deadline, pairs });
        out.push({ address: m.address, amount: m.amount, payload: m.payload! });
    }
    need(sum === ask.amountIn, "another amount than agreed");
    const kept = buy ? BigInt(ask.cutBps ?? 0) : 0n;
    need(kept === 0n ? least >= ask.minOut : (least * (10001n - kept)) / 10000n >= ask.minOut, "less could come back than agreed");
    const want = kept === 0n ? ask.minOut : (ask.minOut * 10000n) / (10001n - kept);
    need(legs.reduce((t, l) => { const share = (want * l.amountIn) / sum; return l.min < share ? t + share - l.min : t; }, 0n) * 10000n <= want * BigInt(Math.max(APART_BPS, ask.impactBps ?? 0)), "a part asks for less than its share");
    need(legs.length === 1 || legs.every((l) => l.exchange !== "launchpad"), "a launch traded in several messages");
    ask.fees.forEach((f, i) => {
        const m = q.messages[q.messages.length - feeCount + i];
        need(nano(m) === f.nano && friendly(m.address).raw === f.to, "another fee than agreed");
        const s = parseBoc(m.payload ?? no("another fee than agreed")).read();
        need(s.uint(32) === 0n && s.left > 0 && s.left <= 800 && s.left % 8 === 0 && s.refsLeft === 0, "another fee than agreed");
        out.push({ address: m.address, amount: m.amount, payload: m.payload! });
    });
    return { ok: true, request: { validUntil: q.validUntil, from: wallet, network: "-239", messages: out }, legs, gasNano: gas, accounts: [...runs] };
}
