#!/usr/bin/env node
// Editor smoke test — real headless-Chrome CDP session against the built
// binary. Catches the bug class Go tests can't see: alpine-csp directive
// errors, async state races, modal behavior, zero-tolerance console errors.
//
//   make smoke          (builds ./logo-generator, then runs this)
//   node scripts/smoke-editor.mjs [--url http://127.0.0.1:8181] [--site acme]
//
// Env: CHROME_BIN overrides browser discovery, SMOKE_SITE sets the site.
import { spawn, execSync } from "node:child_process";
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";

const args = process.argv.slice(2);
const opt = (name, dflt) => {
  const i = args.indexOf(`--${name}`);
  return i >= 0 ? args[i + 1] : dflt;
};
const SITE = process.env.SMOKE_SITE || opt("site", "acme");
const BIN = opt("bin", "./logo-generator");
const PORT = 8181;
const BASE = `http://127.0.0.1:${PORT}`;

// ---- helpers ---------------------------------------------------------------
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const fails = [];
const check = (name, ok, detail = "") => {
  console.log(
    `${ok ? "PASS" : "FAIL"}  ${name}${detail ? `  — ${detail}` : ""}`,
  );
  if (!ok) fails.push(name);
};

function chromeBin() {
  const c = [
    process.env.CHROME_BIN,
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
    "google-chrome",
    "google-chrome-stable",
    "chromium",
    "chromium-browser",
  ].filter(Boolean);
  for (const b of c) {
    try {
      execSync(`"${b}" --version`, { stdio: "ignore" });
      return b;
    } catch {
      /* next */
    }
  }
  throw new Error("no Chrome/Chromium found — set CHROME_BIN");
}

// ---- editor server ---------------------------------------------------------
// Runs on a temporary copy of the site config and output folder: the checks
// below save, rename and delete for real. Templates and images still come
// from the repo. Output is SVG-only, so no converter tools are needed.
const work = mkdtempSync(join(tmpdir(), "smoke-site-"));
const cfgPath = (name) => join(work, "configs", `${name}.json`);
const readCfg = (name) => JSON.parse(readFileSync(cfgPath(name), "utf8"));
mkdirSync(join(work, "configs"));
const seed = JSON.parse(readFileSync(`configs/${SITE}.json`, "utf8"));
seed.output = { ...seed.output, formats: ["svg"] };
writeFileSync(cfgPath(SITE), JSON.stringify(seed, null, 2));
const server = spawn(
  BIN,
  ["-ui", "-configs", join(work, "configs"), "-out", join(work, "output")],
  { stdio: ["ignore", "pipe", "pipe"] },
);
const srvOut = [];
server.stdout.on("data", (d) => srvOut.push(String(d)));
server.stderr.on("data", (d) => srvOut.push(String(d)));

// ---- chrome + cdp ----------------------------------------------------------
const ud = mkdtempSync(join(tmpdir(), "smoke-"));
const chromeErr = [];
const chrome = spawn(
  chromeBin(),
  [
    "--headless=new",
    "--disable-gpu",
    "--no-sandbox",
    "--disable-dev-shm-usage",
    "--no-first-run",
    `--user-data-dir=${ud}`,
    "--remote-debugging-port=0",
    "about:blank",
  ],
  { stdio: ["ignore", "ignore", "pipe"] },
);
chrome.stderr.on("data", (d) => chromeErr.push(String(d)));

// DevToolsActivePort is Chrome's stable port-discovery file (written into
// the user-data-dir); the "DevTools listening" stderr line is not emitted
// on every platform/headless build.
const wsPort = await (async () => {
  const pf = join(ud, "DevToolsActivePort");
  for (let i = 0; i < 80; i++) {
    try {
      const port = Number.parseInt(readFileSync(pf, "utf8"), 10);
      if (port > 0) return port;
    } catch {
      /* file not written yet — retry */
    }
    await sleep(250);
  }
  throw new Error(
    `chrome debug port timeout\n${chromeErr.join("").slice(-2000)}`,
  );
})();

let msgId = 0;
const pending = new Map();
const jsErrors = [];
// Chrome prints "DevTools listening" before the HTTP endpoint accepts
// connections — poll /json/list rather than racing a single fetch.
// nosemgrep: typescript.react.security.react-insecure-request.react-insecure-request -- loopback-only CDP endpoint
let pageTarget;
for (let i = 0; i < 60; i++) {
  try {
    const targets = await fetch(`http://127.0.0.1:${wsPort}/json/list`).then(
      (r) => r.json(),
    );
    pageTarget = targets.find((x) => x.type === "page");
    if (pageTarget) break;
  } catch {
    /* endpoint not up yet — retry */
  }
  await new Promise((r) => setTimeout(r, 250));
}
if (!pageTarget) throw new Error("chrome devtools endpoint never came up");
const wsUrl = pageTarget.webSocketDebuggerUrl;
const ws = new WebSocket(wsUrl);
await new Promise((r) => (ws.onopen = r));
ws.onmessage = (m) => {
  const d = JSON.parse(m.data);
  if (d.id && pending.has(d.id)) {
    pending.get(d.id)(d);
    pending.delete(d.id);
  }
  if (d.method === "Runtime.exceptionThrown")
    jsErrors.push(
      (
        d.params.exceptionDetails.exception?.description ||
        d.params.exceptionDetails.text ||
        ""
      ).slice(0, 200),
    );
  if (d.method === "Runtime.consoleAPICalled" && d.params.type === "error")
    jsErrors.push(
      "console.error: " +
        d.params.args
          .map((a) => a.value ?? a.description ?? "")
          .join(" ")
          .slice(0, 200),
    );
};
const send = (method, params = {}) =>
  new Promise((res) => {
    const i = ++msgId;
    pending.set(i, res);
    ws.send(JSON.stringify({ id: i, method, params }));
  });
const ev = async (expression) => {
  const r = await send("Runtime.evaluate", {
    expression,
    returnByValue: true,
    awaitPromise: true,
  });
  if (r.result?.exceptionDetails)
    jsErrors.push(
      "eval: " +
        (r.result.exceptionDetails.exception?.description || "").slice(0, 200),
    );
  return r.result?.result?.value;
};
const app = `Alpine.$data(document.body)`;
const modal = (id) =>
  `(document.getElementById('${id}')&&getComputedStyle(document.getElementById('${id}')).display)`;

try {
  // wait for editor
  for (let i = 0; i < 60; i++) {
    // nosemgrep: typescript.react.security.react-insecure-request.react-insecure-request -- loopback-only smoke test; BASE is always 127.0.0.1
    const up = await fetch(`${BASE}/api/ping`)
      .then((r) => r.ok)
      .catch(() => false);
    if (up) break;
    if (i === 59) throw new Error(`editor never came up: ${srvOut.join("")}`);
    await sleep(250);
  }

  await send("Runtime.enable");
  await send("Page.navigate", { url: `${BASE}/?site=${SITE}` });
  await sleep(3000);

  // -- 1. site + config load --------------------------------------------------
  const init = await ev(
    `(()=>{const a=${app};return {site:a.site,cfg:(a.configText||'').length,fonts:(a.fonts||[]).length}})()`,
  );
  check(
    "site loads",
    init?.site === SITE && init.cfg > 100,
    JSON.stringify(init),
  );

  // -- 2. global font row -----------------------------------------------------
  const font = await ev(
    `(()=>{const a=${app};const n=document.querySelector('.columns .font-none');const p=document.querySelector('.columns .font-prev');return {sel:a.fontSel,noneVisible:n&&!n.hidden&&getComputedStyle(n).display!=='none',prevVisible:p&&!p.hidden&&getComputedStyle(p).display!=='none'}})()`,
  );
  check(
    "font row shows selection or placeholder",
    font && (font.sel ? font.prevVisible : font.noneVisible),
    JSON.stringify(font),
  );

  // -- 3. font modal: open, Escape, backdrop, row pick -------------------------
  await ev(`${app}.openFontPick('global')`);
  await sleep(700);
  const rows = await ev(
    `document.querySelectorAll('#font-modal .frow').length`,
  );
  check(
    "font modal opens with rows",
    (await ev(modal("font-modal"))) === "grid" && rows === init?.fonts,
    `${rows} rows`,
  );
  await ev(
    `window.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}))`,
  );
  await sleep(300);
  check("Escape closes font modal", (await ev(modal("font-modal"))) === "none");
  await ev(`${app}.openFontPick('global')`);
  await sleep(400);
  await ev(
    `document.getElementById('font-modal').dispatchEvent(new MouseEvent('click',{bubbles:true}))`,
  );
  await sleep(300);
  check(
    "backdrop closes font modal",
    (await ev(modal("font-modal"))) === "none",
  );
  await ev(`${app}.openFontPick('global')`);
  await sleep(400);
  if (rows > 0) {
    await ev(`document.querySelector('#font-modal .frow')?.click()`);
    await sleep(400);
    const picked = await ev(
      `(()=>{const a=${app};return {sel:a.fontSel,closed:getComputedStyle(document.getElementById('font-modal')).display}})()`,
    );
    check(
      "row pick selects + closes",
      picked?.closed === "none" && !!picked.sel,
      picked?.sel,
    );
  } else {
    check("row pick selects + closes", true, "skipped (no fonts)");
  }

  // -- 4. image modal ----------------------------------------------------------
  await ev(`${app}.openPick()`);
  await sleep(700);
  check("image modal opens", (await ev(modal("modal"))) === "grid");
  await ev(
    `window.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}))`,
  );
  await sleep(300);
  check("Escape closes image modal", (await ev(modal("modal"))) === "none");
  await ev(`${app}.openPick()`);
  await sleep(400);
  await ev(
    `document.getElementById('modal').dispatchEvent(new MouseEvent('click',{bubbles:true}))`,
  );
  await sleep(300);
  check("backdrop closes image modal", (await ev(modal("modal"))) === "none");

  // -- 5. global settings: template select + formats + dirty save --------------
  const gs = await ev(
    `(()=>{const a=${app};const s=document.querySelector('#gs select');return {tpl:a.templatePath(),opts:s?.options.length}})()`,
  );
  check("template select populated", !!gs?.tpl && gs.opts >= 1, gs?.tpl);
  await ev(`${app}.fmtToggle('jpg')`);
  await sleep(400);
  const dirty = await ev(
    `(()=>{const a=${app};const b=[...document.querySelectorAll('.card .h2-tools button')].find(b=>b.textContent.trim()==='save');return {dirty:a.cfgDirty(),fmts:JSON.parse(a.configText).output?.formats,saveShown:b&&!b.hidden}})()`,
  );
  check(
    "format toggle marks dirty + save appears",
    dirty?.dirty === true &&
      dirty.saveShown === true &&
      dirty.fmts?.includes("jpg"),
    JSON.stringify(dirty?.fmts),
  );
  await ev(`${app}.fmtToggle('jpg')`); // revert — must not mutate the on-disk config

  // -- 6. template mapping -----------------------------------------------------
  await ev(`${app}.openMap()`);
  await sleep(900);
  const mp = await ev(
    `(()=>{const a=${app};return {open:a.mapOpen,els:(a.mapElements||[]).length,fps:Object.keys(a.mapFp||{}).length}})()`,
  );
  check(
    "map modal finds elements",
    mp?.open === true && mp.els >= 5,
    `${mp?.els} elements`,
  );
  await ev(`(()=>{const a=${app};a.mapOpen=false})()`);

  // Templates in the temp folder: fill writes <template>-filled.svg next to it.
  const tplPath = join(work, "t.svg");
  const filledPath = join(work, "t-filled.svg");
  const badPath = join(work, "bad.svg");
  writeFileSync(
    tplPath,
    `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><rect id="Box" x="10" y="10" width="20" height="20"><title>t</title></rect><text id="T"/><circle id="Dot" cx="80" cy="80" r="5"/><g transform="translate(50 0)"><path id="Moved" d="m1 2h10v5z"/></g></svg>`,
  );
  writeFileSync(badPath, `<svg><rect id="Box"></svg>`);
  const originalTpl = await ev(`${app}.templatePath()`);
  await ev(
    `(async()=>{const a=${app};await a.tplChanged(${JSON.stringify(tplPath)});await a.openMap();a.mapAssign.image1='Box';a.mapAssign.text1='T';await a.mapApply()})()`,
  );
  const moved = await ev(
    `(()=>{const d=document.querySelector('.region[data-el="Moved"]');return d&&[d.style.left,d.style.top,d.style.width,d.style.height].join(' ')})()`,
  );
  check(
    "outline follows the group transform",
    moved === "51% 2% 10% 5%",
    moved,
  );
  const filled = existsSync(filledPath) ? readFileSync(filledPath, "utf8") : "";
  check(
    "map → apply writes a filled template",
    filled.includes('<image id="Box" href="{{image1}}"') &&
      filled.includes('<text id="T">{{text1}}</text><circle id="Dot"') &&
      !filled.includes("</rect>"),
    filled,
  );
  const bad = await ev(
    `(async()=>{const a=${app};await a.tplChanged(${JSON.stringify(badPath)});return {regions:a.regions,shown:document.body.innerText.includes('template is not valid XML')}})()`,
  );
  check(
    "a malformed template shows an error",
    bad?.regions === null && bad.shown,
    JSON.stringify(bad),
  );
  await ev(`${app}.tplChanged(${JSON.stringify(originalTpl)})`);

  // -- 7. edit → apply → save ---------------------------------------------------
  // Drives the real textarea and buttons, so broken bindings fail too.
  const until = async (fn) => {
    for (let i = 0; i < 100; i++) {
      try {
        if (await fn()) return true;
      } catch {
        /* file not written yet — retry */
      }
      await sleep(100);
    }
    return false;
  };
  const click = (label) =>
    ev(
      `(()=>{const b=[...document.querySelectorAll('button')].find(b=>b.textContent.trim()===${JSON.stringify(label)}&&b.offsetParent);b?.click();return !!b})()`,
    );
  const genText = `document.querySelector('[x-ref=gen]').textContent`;
  const EDITED = "Smoke & <Test>";
  await ev(
    `(()=>{const a=${app};a.openEditor(a.regions.find(e=>e.slot==='text1'))})()`,
  );
  const typed = await until(() =>
    ev(
      `(()=>{const t=document.querySelector('[x-ref=seText]');if(!t?.offsetParent)return false;t.value=${JSON.stringify(EDITED)};t.dispatchEvent(new Event('input',{bubbles:true}));return true})()`,
    ),
  );
  check(
    "typing in the slot editor updates the preview",
    typed &&
      (await until(async () => (await ev(genText))?.includes(EDITED))) &&
      readCfg(SITE).text.text1 === seed.text.text1,
  );
  check(
    "apply puts the edit in the config",
    (await until(() => click("apply"))) &&
      (await until(() =>
        ev(
          `JSON.parse(${app}.configText).text.text1===${JSON.stringify(EDITED)}`,
        ),
      )),
  );
  check(
    "save writes the config file",
    (await until(() => click("save"))) &&
      (await until(() => readCfg(SITE).text.text1 === EDITED)) &&
      (await until(() => ev(`!${app}.cfgDirty()`))),
  );

  await ev(
    `(()=>{const c=[...document.querySelectorAll('#slot-editor input[type=color]')].at(-1);c.value='#ff0000';c.dispatchEvent(new Event('input',{bubbles:true}))})()`,
  );
  check(
    "picking a color adds it to the slot",
    (await until(() => click("apply"))) &&
      (await until(() =>
        ev(
          `(()=>{const t=JSON.parse(${app}.configText).text.text1;return t.color==='#ff0000'&&t.text===${JSON.stringify(EDITED)}})()`,
        ),
      )),
  );

  // -- 8. render ----------------------------------------------------------------
  const outSvg = join(work, "output", seed.name, "logo.svg");
  check(
    "render writes the output and lists it",
    (await until(() => click("render all formats"))) &&
      (await until(() =>
        readFileSync(outSvg, "utf8").includes("Smoke &amp; &lt;Test&gt;"),
      )) &&
      (await until(() =>
        ev(
          `${app}.filesList.includes(${JSON.stringify(`${seed.name}/logo.svg`)})`,
        ),
      )),
  );

  // -- 9. duplicate, rename, delete ----------------------------------------------
  // prompt()/confirm() would block the page; answer them from here.
  const siteIs = (name) => ev(`${app}.site===${JSON.stringify(name)}`);
  await ev(
    `window.prompt=()=>'smoke-copy';window.confirm=()=>true;void ${app}.dupSite()`,
  );
  check(
    "duplicate creates and opens a copy",
    (await until(() => siteIs("smoke-copy"))) &&
      readCfg("smoke-copy").name === "smoke-copy" &&
      existsSync(cfgPath(SITE)),
  );
  await ev(`window.prompt=()=>'smoke-new';void ${app}.renameSite()`);
  check(
    "rename moves the config",
    (await until(() => siteIs("smoke-new"))) &&
      readCfg("smoke-new").name === "smoke-new" &&
      !existsSync(cfgPath("smoke-copy")),
  );
  await ev(`window.confirm=()=>false;void ${app}.deleteSite()`);
  await sleep(300);
  check("cancelled delete keeps the config", existsSync(cfgPath("smoke-new")));
  await ev(`window.confirm=()=>true;void ${app}.deleteSite()`);
  check(
    "delete removes the config and opens another",
    (await until(() => siteIs(SITE))) &&
      !existsSync(cfgPath("smoke-new")) &&
      existsSync(cfgPath(SITE)),
  );
  await sleep(500); // let the last site load finish before counting errors

  // -- 10. zero JS errors ------------------------------------------------------
  check(
    "zero console errors / exceptions",
    jsErrors.length === 0,
    jsErrors.slice(0, 3).join(" | "),
  );
} finally {
  chrome.kill();
  server.kill();
  rmSync(work, { recursive: true, force: true });
}

if (fails.length) {
  console.log(`\n${fails.length} smoke check(s) failed`);
  process.exit(1);
}
console.log("\nsmoke: all checks passed");
