async function j(method, url, body) {
  const r = await fetch(url, { method, body });
  const t = await r.text();
  let d = {};
  try {
    d = JSON.parse(t);
  } catch {
    d = { error: t };
  }
  if (!r.ok) throw new Error(d.error || `${r.status}`);
  return d;
}

// Unfilled {{slot}} hrefs would be fetched as relative URLs by the
// browser — strip them so the raw template preview doesn't 404.
function injectSvg(host, svg) {
  host.innerHTML = svg;
  host.querySelectorAll("[href],[xlink\\:href]").forEach((el) => {
    for (const a of ["href", "xlink:href"]) {
      if (el.getAttribute(a)?.includes("{{")) el.removeAttribute(a);
    }
  });
}

// aspectOf returns the svg's w/h ratio from its viewBox (falling back to
// width/height attrs) — used to size preview boxes so tall templates
// aren't clipped by a hardcoded ratio.
function aspectOf(svg) {
  const vb = svg?.viewBox?.baseVal;
  if (vb?.width > 0 && vb?.height > 0) return vb.width / vb.height;
  const w = svg?.width?.baseVal?.value;
  const h = svg?.height?.baseVal?.value;
  return w > 0 && h > 0 ? w / h : null;
}

document.addEventListener("alpine:init", () => {
  Alpine.data("editor", () => ({
    sites: [],
    site: "",
    configText: "",
    fonts: [],
    fontSel: "",
    tplList: [],
    savedText: "",
    editOpen: false,
    mapOpen: false,
    modalOpen: false,
    fontModalOpen: false,
    fontPickTarget: "",
    fontSampleTxt: "AaBbGg 123",
    measuring: false,
    imgList: [],
    filesList: [],
    statusMsg: "",
    statusCls: "",
    backdrop: "",
    bgColor: "#888888",
    showRegions: true,
    mkColor: "#e45842",
    mkFont: "",
    mkSize: "",
    draft: null, // {kind, slot, el, value, orig}
    draftKind: "",
    editTitle: "",
    dv: {
      text: "",
      color: "#ffffff",
      src: "",
      recolor: false,
      fill: "#ffffff",
      stroke: "#000000",
    },
    regions: null,
    tplBox: null,
    slotMap: {},
    mapAssign: {},
    mapFp: {},
    mapElements: [],
    allSlots: [
      "image1",
      "image2",
      "image3",
      "image4",
      "image5",
      "image6",
      "text1",
      "text2",
      "text3",
      "text4",
      "text5",
      "text6",
    ],
    timer: null,

    init() {
      void this.loadSites();
      void this.loadFonts();
      void this.loadTemplates();
      window.addEventListener("keydown", (e) => {
        if (e.key !== "Escape") return;
        this.fontModalOpen = false;
        this.modalOpen = false;
        this.mapOpen = false;
      });
      // click an svg element directly (not just its region box)
      this.$refs.tpl.addEventListener("click", (e) => {
        const n = e.target.closest("[id]");
        const el = n && this.regions?.find((x) => x.id === n.id);
        if (el) this.openEditor(el);
      });
      requestAnimationFrame(() => this.sizeSlotEditor());
    },

    // The slot editor card has a fixed height — render each variant
    // (text/image) invisibly and pin the card to the taller one, so
    // switching kinds never resizes the column. The measured height is
    // cached: applying it synchronously on the next load keeps the card
    // stable without paying two forced layouts before first paint.
    async sizeSlotEditor() {
      const card = this.$refs.slotEditor;
      if (!card) return;
      const cached = Number(localStorage.getItem("seHeight"));
      if (cached > 0 && !card.style.height) card.style.height = `${cached}px`;
      this.measuring = true;
      card.style.visibility = "hidden";
      const pinned = card.style.height;
      card.style.height = ""; // measure content, not the pinned box
      let max = 0;
      for (const kind of ["text", "image"]) {
        this.draftKind = kind;
        await this.$nextTick();
        max = Math.max(max, card.offsetHeight);
      }
      this.draftKind = "";
      this.measuring = false;
      card.style.visibility = "";
      card.style.height = pinned; // cover the gap if measure came back 0
      if (max > 0) {
        card.style.height = `${max}px`;
        localStorage.setItem("seHeight", String(max));
      }
    },

    status(msg, ok) {
      this.statusMsg = msg;
      this.statusCls = msg ? (ok ? "ok" : "err") : "";
    },

    // Opens `want` when given, else the ?site= deep link, else the first.
    async loadSites(want) {
      let d;
      try {
        d = await j("GET", "/api/sites");
      } catch (e) {
        this.status(
          `can't load sites: ${e.message} — is -ui running from the repo root?`,
          false,
        );
        return;
      }
      this.sites = d.sites;
      // The <select> needs its new options before `site` can point at one.
      await this.$nextTick();
      const target = want || new URLSearchParams(location.search).get("site");
      const hit = d.sites.find((s) => s.file === target) || d.sites[0];
      if (hit) {
        this.site = hit.file;
        await this.loadSite(hit.file);
      }
    },

    async loadSite(name) {
      try {
        const d = await j("GET", `/api/site?name=${encodeURIComponent(name)}`);
        this.configText = d.config;
        this.savedText = d.config;
        try {
          this.fontSel = JSON.parse(d.config).render?.fontFiles?.[0] || "";
        } catch {
          /* keep current fontSel */
        }
        injectSvg(this.$refs.tpl, d.template || "");
        // Size the stage + preview box from the viewBox immediately —
        // without this they collapse/clip until analyze lands.
        const r = aspectOf(this.$refs.tpl.querySelector("svg"));
        if (r) {
          this.$refs.tplStage.style.aspectRatio = `${r}`;
          this.$refs.tplPreview.style.aspectRatio = `${r}`;
        }
        this.filesList = [];
        if (this.draft) this.closeEditor();
        // A finished preview clears the status, so report on the template after.
        const previewed = this.preview();
        try {
          const a = await j("POST", "/api/template-analyze", d.config);
          await previewed;
          this.regions = a.elements;
          this.tplBox = a.viewBox;
          for (const e of a.elements) if (e.slot) this.slotMap[e.id] = e.slot;
          this.drawRegions();
          const unmapped = a.elements.filter((e) => !e.slot).length;
          if (unmapped)
            this.status(
              `${unmapped} unmapped template region(s) — use map template… or the output keeps the outlines`,
              true,
            );
        } catch (e) {
          this.regions = null;
          this.drawRegions();
          await previewed;
          this.status(e.message, false);
        }
      } catch (e) {
        this.status(e.message, false);
      }
    },

    drawRegions() {
      const ov = this.$refs.tplOverlay;
      ov.innerHTML = "";
      if (!this.regions || !this.tplBox || this.tplBox.length !== 4) {
        ov.hidden = true;
        return;
      }
      const [minX, minY, vbW, vbH] = this.tplBox.map(Number);
      this.$refs.tplStage.style.aspectRatio = `${vbW} / ${vbH}`;
      this.$refs.tplPreview.style.aspectRatio = `${vbW} / ${vbH}`;
      for (const e of this.regions) {
        const d = document.createElement("div");
        d.dataset.el = e.id;
        const slot = this.slotMap[e.id];
        d.className = `region${e.tag === "text" ? " txt" : ""}${slot ? " on" : ""}`;
        const x = ((e.x - minX) / vbW) * 100;
        const y = ((e.y - minY) / vbH) * 100;
        const w = Math.max((e.w / vbW) * 100, 1.2);
        const h = Math.max((e.h / vbH) * 100, 1.2);
        d.style.cssText = `left:${x}%;top:${y}%;width:${w}%;height:${h}%`;
        const b = document.createElement("b");
        b.textContent = slot || e.id;
        d.append(b);
        d.onclick = () => this.openEditor(e);
        ov.append(d);
      }
      ov.hidden = !this.showRegions;
    },

    setBackdrop(css) {
      document.querySelectorAll(".preview").forEach((p) => {
        p.style.background = css;
      });
    },
    backdropChanged() {
      this.setBackdrop(
        this.backdrop === "custom" ? this.bgColor : this.backdrop,
      );
    },

    previewDebounced() {
      clearTimeout(this.timer);
      this.timer = setTimeout(() => this.preview(), 350);
    },
    async preview() {
      try {
        let body = this.configText;
        if (this.draft) {
          const o = JSON.parse(body);
          this.applyDraftTo(o);
          body = JSON.stringify(o);
        }
        const d = await j("POST", "/api/preview", body);
        injectSvg(this.$refs.gen, d.svg);
        const r = aspectOf(this.$refs.gen.querySelector("svg"));
        if (r) this.$refs.gen.style.aspectRatio = `${r}`;
        this.status("");
      } catch (e) {
        this.status(e.message, false);
      }
    },

    patch(fn, runPreview = true) {
      let o;
      try {
        o = JSON.parse(this.configText);
      } catch {
        this.status("invalid JSON", false);
        return;
      }
      fn(o);
      this.configText = JSON.stringify(o, null, 2);
      if (runPreview) void this.preview();
    },

    // -- contextual slot editor --------------------------------
    applyDraftTo(o) {
      const v = this.draft.value;
      if (this.draft.kind === "text") {
        o.text ||= {};
        o.text[this.draft.slot] = v.colored
          ? { text: v.text, color: v.color }
          : v.text;
      } else {
        o.images ||= {};
        o.images[this.draft.slot] =
          v.recolor && (v.fill || v.stroke)
            ? {
                src: v.src,
                ...(v.fill && { fill: v.fill }),
                ...(v.stroke && { stroke: v.stroke }),
              }
            : v.src;
      }
    },

    imgSrc(cur) {
      return typeof cur === "string" ? cur : cur?.src || "";
    },
    srcLabel() {
      return this.dv.src || "(empty)";
    },
    srcIsSvg() {
      const src = this.dv.src || "";
      return (
        src.toLowerCase().endsWith(".svg") || src.startsWith("data:image/svg")
      );
    },

    openEditor(el) {
      const slot = this.slotMap[el.id] || el.slot;
      if (!slot) {
        this.status(`${el.id} has no slot — use map template…`, false);
        return;
      }
      let o;
      try {
        o = JSON.parse(this.configText);
      } catch {
        this.status("invalid JSON", false);
        return;
      }
      const kind = el.tag === "text" ? "text" : "image";
      const cur = kind === "text" ? o.text?.[slot] : o.images?.[slot];
      this.dv =
        kind === "text"
          ? {
              text: typeof cur === "string" ? cur : cur?.text || "",
              color:
                typeof cur === "object" && cur
                  ? cur.color || "#ffffff"
                  : "#ffffff",
              // The picker always shows a color; only write one that the
              // config had or the user picked, else the template's applies.
              colored: Boolean(cur?.color),
            }
          : {
              src: this.imgSrc(cur),
              recolor: !!(cur?.fill || cur?.stroke),
              fill: cur?.fill || "#ffffff",
              stroke: cur?.stroke || "#000000",
            };
      this.draft = {
        kind,
        slot,
        el: el.id,
        value: this.dv,
        orig: { ...this.dv },
      };
      this.draftKind = kind;
      document.querySelectorAll(".region.sel").forEach((r) => {
        r.classList.remove("sel");
      });
      document
        .querySelector(`.region[data-el="${el.id}"]`)
        ?.classList.add("sel");
      this.editTitle = `${slot} → ${el.id}`;
      this.editOpen = true;
    },

    closeEditor() {
      this.draft = null;
      this.editOpen = false;
      this.draftKind = "";
      document.querySelectorAll(".region.sel").forEach((r) => {
        r.classList.remove("sel");
      });
      void this.preview();
    },

    isDirty() {
      return (
        this.draft &&
        JSON.stringify(this.dv) !== JSON.stringify(this.draft.orig)
      );
    },
    changed() {
      void this.preview();
    },
    colorPicked() {
      this.dv.colored = true;
      this.changed();
    },

    sw(pre, post) {
      const t = this.$refs.seText;
      t.setRangeText(
        pre + t.value.slice(t.selectionStart, t.selectionEnd) + post,
        t.selectionStart,
        t.selectionEnd,
        "select",
      );
      this.dv.text = t.value;
      this.changed();
    },
    swColor() {
      this.sw(`[${this.mkColor}]`, "[/]");
    },
    swFont() {
      const fam = this.mkFont;
      if (!fam) return;
      this.mkFont = "";
      this.sw(`[font:${fam}]`, "[/]");
    },
    swSize() {
      const n = Number.parseFloat(this.mkSize);
      if (!n || n <= 0) return;
      this.sw(`[size:${n}]`, "[/]");
    },
    fontFamilies() {
      return [...new Set(this.fonts.map((f) => f.family).filter(Boolean))].sort(
        (a, b) => a.localeCompare(b),
      );
    },
    fontStyle(f) {
      return f ? `font-family:'${String(f).replace(/'/g, "")}'` : "";
    },
    fontFamilyFor(path) {
      return this.fonts.find((f) => f.path === path)?.family || "";
    },
    // font picker modal — every row renders the sample in that family
    async openFontPick(target) {
      this.fontPickTarget = target;
      if (!this.fonts.length) await this.loadFonts();
      this.fontSampleTxt =
        target === "markup" ? this.selText() || "AaBbGg 123" : "AaBbGg 123";
      this.fontModalOpen = true;
    },
    selText() {
      const ta = this.$refs.seText;
      if (!ta) return "";
      return ta.value
        .substring(ta.selectionStart, ta.selectionEnd)
        .replace(/\[\/?[a-z:#][^\]]*\]/g, "")
        .slice(0, 48);
    },
    fontPickRows() {
      if (!this.fontModalOpen) return []; // rows only exist while open
      if (this.fontPickTarget === "markup") {
        return this.fontFamilies().map((f) => ({ label: f, family: f }));
      }
      return this.fonts.map((f) => ({
        label: this.fontLabel(f),
        family: f.family,
        path: f.path,
      }));
    },
    pickFontRow(r) {
      if (this.fontPickTarget === "markup") {
        this.mkFont = r.family;
        this.swFont();
      } else {
        this.fontSel = r.path;
        this.fontChanged();
      }
      this.fontModalOpen = false;
    },

    selFontLabel() {
      const fam = this.fontFamilyFor(this.fontSel);
      if (fam) return fam;
      return this.fontSel ? this.fontSel.split("/").pop() : "";
    },
    fontLabel(f) {
      return `${f.name}${f.family ? ` — ${f.family}` : ""}`;
    },

    applyEdit() {
      if (!this.draft) return;
      this.patch((o) => this.applyDraftTo(o));
      this.draft.orig = { ...this.dv };
      this.status(`${this.draft.slot} applied — press save to persist`, true);
    },
    resetRecolor() {
      this.dv.fill = "#ffffff";
      this.dv.stroke = "#000000";
      this.changed();
    },

    // image picker modal — writes into the open draft
    async openPick() {
      try {
        const d = await j("GET", "/api/images");
        if (!d.images.length) {
          this.status("no files in assets/images", false);
          return;
        }
        this.imgList = d.images;
        this.modalOpen = true;
      } catch (e) {
        this.status(e.message, false);
      }
    },
    assetUrl(i) {
      return `/asset/${i.path.replace("assets/", "")}`;
    },
    pickImg(i) {
      if (this.draft?.kind === "image") {
        this.dv.src = i.path;
        this.changed();
      }
      this.closeModal();
    },
    closeModal() {
      this.modalOpen = false;
    },

    async loadFonts() {
      try {
        const d = await j("GET", "/api/fonts");
        this.fonts = d.fonts;
      } catch {
        /* no assets/fonts dir */
      }
    },
    fontChanged() {
      const path = this.fontSel;
      if (!path) return;
      const it = this.fonts.find((f) => f.path === path);
      const family =
        it?.family ||
        path
          .split("/")
          .pop()
          .replace(/\.[^.]+$/, "");
      this.patch((o) => {
        o.render ||= {};
        o.render.fontFiles = [path];
        o.render.fontFamily = family;
      });
    },
    async loadTemplates() {
      try {
        const d = await j("GET", "/api/templates");
        this.tplList = d.templates;
      } catch {
        /* no assets/templates dir */
      }
    },
    cfgParse() {
      try {
        return JSON.parse(this.configText);
      } catch {
        return null;
      }
    },
    cfgDirty() {
      return this.configText !== this.savedText;
    },
    cfgName() {
      return this.cfgParse()?.name || "";
    },
    templatePath() {
      return this.cfgParse()?.template || "";
    },
    tplOptions() {
      const cur = this.templatePath();
      return cur && !this.tplList.some((t) => t.path === cur)
        ? [
            { name: `${cur} (not in assets/templates)`, path: cur },
            ...this.tplList,
          ]
        : this.tplList;
    },
    nameChanged(v) {
      this.patch((o) => {
        o.name = v;
      }, false);
    },
    async tplChanged(v) {
      this.patch((o) => {
        o.template = v;
      }, false);
      // In this order: a finished preview clears the status, which would hide
      // a template error.
      await this.preview();
      await this.refreshTemplate();
    },
    async refreshTemplate() {
      try {
        const d = await j("POST", "/api/template-analyze", this.configText);
        if (d.svg) {
          injectSvg(this.$refs.tpl, d.svg);
          const r = aspectOf(this.$refs.tpl.querySelector("svg"));
          if (r) {
            this.$refs.tplStage.style.aspectRatio = `${r}`;
            this.$refs.tplPreview.style.aspectRatio = `${r}`;
          }
        }
        this.regions = d.elements;
        this.tplBox = d.viewBox;
        this.slotMap = {};
        for (const e of d.elements) if (e.slot) this.slotMap[e.id] = e.slot;
        this.drawRegions();
      } catch (e) {
        this.regions = null;
        this.drawRegions();
        this.status(e.message, false);
      }
    },
    fmtSet() {
      const f = this.cfgParse()?.output?.formats;
      return Array.isArray(f)
        ? f.map((x) =>
            String(x)
              .toLowerCase()
              .replace(/^jpeg$/, "jpg"),
          )
        : [];
    },
    fmtHas(f) {
      return this.fmtSet().includes(f);
    },
    fmtToggle(f) {
      this.patch((o) => {
        const cur = (o.output?.formats || []).map((x) =>
          String(x)
            .toLowerCase()
            .replace(/^jpeg$/, "jpg"),
        );
        const next = cur.includes(f) ? cur.filter((x) => x !== f) : [...cur, f];
        o.output ||= {};
        o.output.formats = next;
      });
    },

    // -- template mapping --------------------------------------
    elsFor(slot) {
      const want = slot.startsWith("text") ? "text" : "fig";
      return this.mapElements.filter(
        (e) => (e.tag === "text") === (want === "text"),
      );
    },
    mapOptLabel(e) {
      const dims = e.w ? ` (${Math.round(e.w)}×${Math.round(e.h)})` : "";
      const txt = e.text ? ` "${e.text.slice(0, 24)}"` : "";
      return `${e.id}${txt}${dims}`;
    },
    async openMap() {
      try {
        const d = await j("POST", "/api/template-analyze", this.configText);
        this.regions = d.elements;
        this.tplBox = d.viewBox;
        this.mapElements = d.elements;
        this.mapFp = {};
        for (const e of d.elements) if (e.fp) this.mapFp[e.id] = e.fp;
        for (const e of d.elements) if (e.slot) this.slotMap[e.id] = e.slot;
        this.mapAssign = {};
        for (const [el, slot] of Object.entries(this.slotMap))
          this.mapAssign[slot] = el;
        this.drawRegions();
        this.mapOpen = true;
      } catch (e) {
        this.status(e.message, false);
      }
    },
    mapAssigned(slot) {
      // one element per slot: selecting el for this slot clears any
      // other slot that held it; slotMap rebuilds on apply.
      const el = this.mapAssign[slot];
      for (const s of this.allSlots) {
        if (s !== slot && this.mapAssign[s] === el) this.mapAssign[s] = "";
      }
      this.slotMap = {};
      for (const s of this.allSlots) {
        if (this.mapAssign[s]) this.slotMap[this.mapAssign[s]] = s;
      }
      this.drawRegions();
    },
    mapCancel() {
      this.mapOpen = false;
    },
    async mapApply() {
      const mapping = {};
      for (const s of this.allSlots) {
        if (this.mapAssign[s]) mapping[s] = this.mapAssign[s];
      }
      if (!Object.keys(mapping).length) {
        this.status("no slots assigned", false);
        return;
      }
      try {
        const d = await j(
          "POST",
          "/api/template-fill",
          JSON.stringify({
            config: JSON.parse(this.configText),
            mapping,
            fps: this.mapFp,
          }),
        );
        this.patch((o) => {
          o.template = d.template;
        });
        this.mapOpen = false;
        this.status(`wrote ${d.template}`, true);
      } catch (e) {
        this.status(e.message, false);
      }
    },

    async dupSite() {
      const to = prompt(
        `duplicate configs/${this.site}.json as:`,
        `${this.site}-copy`,
      );
      if (!to) return;
      try {
        await j(
          "POST",
          `/api/duplicate?name=${encodeURIComponent(this.site)}&to=${encodeURIComponent(to)}`,
        );
        await this.loadSites(to);
        this.status(`duplicated → configs/${to}.json`, true);
      } catch (e) {
        this.status(e.message, false);
      }
    },

    async renameSite() {
      const to = prompt(`rename configs/${this.site}.json to:`, this.site);
      if (!to || to === this.site) return;
      try {
        await j(
          "POST",
          `/api/rename?name=${encodeURIComponent(this.site)}&to=${encodeURIComponent(to)}`,
        );
        await this.loadSites(to);
        this.status(`renamed → configs/${to}.json`, true);
      } catch (e) {
        this.status(e.message, false);
      }
    },

    async deleteSite() {
      if (
        !confirm(
          `delete configs/${this.site}.json permanently? this cannot be undone.`,
        )
      )
        return;
      try {
        await j("POST", `/api/delete?name=${encodeURIComponent(this.site)}`);
        await this.loadSites();
        this.status("config deleted", true);
      } catch (e) {
        this.status(e.message, false);
      }
    },

    async save() {
      try {
        const name = this.site;
        await j(
          "POST",
          `/api/save?name=${encodeURIComponent(name)}`,
          this.configText,
        );
        this.savedText = this.configText;
        this.status(`saved configs/${name}.json`, true);
      } catch (e) {
        this.status(e.message, false);
      }
    },

    fileUrl(f) {
      return `/out/${f}`;
    },
    async renderAll() {
      try {
        // SSE when the server streams: each wrote lands live instead
        // of one response after the slowest converter finishes.
        const resp = await fetch(`/api/render?name=${encodeURIComponent(this.site)}`, {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            Accept: "text/event-stream",
          },
          body: this.configText,
        });
        if (!resp.ok) {
          const d = await resp.json().catch(() => ({}));
          throw new Error(d.error || `${resp.status} ${resp.statusText}`);
        }
        if (!resp.headers.get("content-type")?.includes("event-stream")) {
          const d = await resp.json();
          this.status(`wrote: ${d.files.join(", ")}`, true);
          this.filesList = d.files;
          return;
        }
        const rd = resp.body.getReader();
        const dec = new TextDecoder();
        const wrote = [];
        let buf = "";
        for (;;) {
          const { done, value } = await rd.read();
          if (done) break;
          buf += dec.decode(value, { stream: true });
          const frames = buf.split("\n\n");
          buf = frames.pop();
          for (const frame of frames) {
            const line = frame.trim();
            if (!line.startsWith("data:")) continue;
            const ev = JSON.parse(line.slice(5));
            if (ev.error) throw new Error(ev.error);
            if (ev.file) {
              wrote.push(ev.file);
              this.status(`wrote: ${wrote.join(", ")}`, true);
            }
            if (ev.done) this.filesList = ev.files;
          }
        }
      } catch (e) {
        this.status(e.message, false);
      }
    },
  }));
});
