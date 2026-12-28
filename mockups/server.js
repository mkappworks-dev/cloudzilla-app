#!/usr/bin/env node
// Zero-dependency static server for the mockups. Run: node mockups/server.js [port]
const http = require("node:http");
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync } = require("node:child_process");

const ROOT = __dirname;
const PORT = Number(process.argv[2] || process.env.PORT || 4000);
const CSS_ROUTE = "/assets/tailwind.css";
const VALIDATION_ROUTE = "/assets/field-validation.js";
const VALIDATION_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "field-validation.js");
const SECTIONS_ROUTE = "/assets/settings-sections.js";
const SECTIONS_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "settings-sections.js");
const SELECT_ROUTE = "/assets/select-enhance.js";
const SELECT_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "select-enhance.js");
const STRIP_ROUTE = "/assets/scroll-strip.js";
const STRIP_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "scroll-strip.js");
const FOLDS_ROUTE = "/assets/sidebar-folds.js";
const FOLDS_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "sidebar-folds.js");
const SEP_ROUTE = "/assets/meta-sep.js";
const SEP_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "meta-sep.js");
const COPY_ROUTE = "/assets/copy.js";
const COPY_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "copy.js");
const DIFF_WRAP_ROUTE = "/assets/diff-wrap.js";
const DIFF_WRAP_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "diff-wrap.js");
const DIFF_THREADS_ROUTE = "/assets/diff-threads.js";
const DIFF_THREADS_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "diff-threads.js");
const LINE_RANGES_ROUTE = "/assets/diff-line-ranges.js";
const LINE_RANGES_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "diff-line-ranges.js");
const POPOVER_ROUTE = "/assets/popover-fit.js";
const POPOVER_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "popover-fit.js");
const TOOLBAR_ROUTE = "/assets/markdown-toolbar.js";
const TOOLBAR_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "markdown-toolbar.js");
const SUGGEST_ROUTE = "/assets/name-suggest.js";
const SUGGEST_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "name-suggest.js");
const BAN_ROUTE = "/assets/ban-dialogs.js";
const BAN_FILE = path.join(ROOT, "..", "cmd", "server", "frontend", "static", "ban-dialogs.js");
const NAMES = [
  ["user", "ada-silva"], ["user", "adrian-kowal"], ["user", "aiko-tanaka"], ["user", "daisy"], ["user", "mallory"],
  ["user", "mariam"], ["user", "mkappworks"], ["user", "priya"], ["user", "rchen"],
  ["org", "acme-corp"], ["org", "openforge"], ["org", "stitch-labs"],
  ["team", "cloudzilla/docs"], ["team", "cloudzilla/platform"],
];
const CACHE_DIR = path.join(ROOT, ".cache");
const CSS_OUT = path.join(CACHE_DIR, "tailwind.css");

const TYPES = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".svg": "image/svg+xml",
  ".json": "application/json",
};

// bin/tailwindcss is gitignored, so a linked worktree has none of its own: fall back to the main checkout's.
function findTailwind() {
  const candidates = [process.env.TAILWIND, path.join(ROOT, "..", "bin", "tailwindcss")];
  try {
    const common = execFileSync("git", ["-C", ROOT, "rev-parse", "--path-format=absolute", "--git-common-dir"], {
      encoding: "utf8",
    }).trim();
    candidates.push(path.join(common, "..", "bin", "tailwindcss"));
  } catch {
    // not in a git checkout; the other candidates still apply
  }
  return candidates.find((p) => p && fs.existsSync(p));
}

function sources() {
  const pages = fs.readdirSync(ROOT).filter((f) => /\.(html|js)$/.test(f) && f !== "server.js");
  return [
    path.join(ROOT, "input.css"),
    path.join(ROOT, "..", "tailwind", "input.css"),
    path.join(ROOT, "..", "cmd", "server", "frontend", "static", "code-themes.css"),
  ].concat(
    pages.map((f) => path.join(ROOT, f)),
  );
}

function buildCSS() {
  const built = fs.existsSync(CSS_OUT) ? fs.statSync(CSS_OUT).mtimeMs : 0;
  if (sources().every((f) => fs.statSync(f).mtimeMs <= built)) return;
  const bin = findTailwind();
  if (!bin) {
    throw new Error("Tailwind CLI not found. Run `make setup-tailwind` or set TAILWIND=/path/to/tailwindcss.");
  }
  fs.mkdirSync(CACHE_DIR, { recursive: true });
  const started = new Date();
  execFileSync(bin, ["-i", path.join(ROOT, "input.css"), "-o", CSS_OUT], { stdio: ["ignore", "ignore", "pipe"] });
  // Tailwind leaves the file untouched when its output is unchanged, which would rebuild on every request.
  fs.utimesSync(CSS_OUT, started, started);
}

// Answers as the app's GET /search/people does.
function people(params) {
  const q = (params.get("q") || "").trim().replace(/^@/, "").toLowerCase();
  return NAMES.filter(
    ([kind, name]) =>
      q.length > 1 &&
      (kind === "user" || (kind === "org" && params.has("orgs")) || (kind === "team" && params.has("repo"))) &&
      name.split("/").concat(name).some((part) => part.startsWith(q)),
  ).map(([kind, name]) => ({ name, kind }));
}

function resolveFile(urlPath) {
  const rel = decodeURIComponent(urlPath).replace(/^\/+/, "");
  const abs = path.resolve(ROOT, rel || "index.html");
  if (abs !== ROOT && !abs.startsWith(ROOT + path.sep)) return null;
  if (abs.startsWith(CACHE_DIR)) return null;
  for (const candidate of [abs, abs + ".html", path.join(abs, "index.html")]) {
    if (fs.existsSync(candidate) && fs.statSync(candidate).isFile()) return candidate;
  }
  return null;
}

http
  .createServer((req, res) => {
    const { pathname, searchParams } = new URL(req.url, "http://localhost");
    if (pathname === "/search/people") {
      res.writeHead(200, { "content-type": TYPES[".json"] }).end(JSON.stringify(people(searchParams)));
      return;
    }
    try {
      let file;
      if (pathname === CSS_ROUTE) {
        buildCSS();
        file = CSS_OUT;
      } else if (pathname === VALIDATION_ROUTE) {
        file = VALIDATION_FILE;
      } else if (pathname === SECTIONS_ROUTE) {
        file = SECTIONS_FILE;
      } else if (pathname === SELECT_ROUTE) {
        file = SELECT_FILE;
      } else if (pathname === STRIP_ROUTE) {
        file = STRIP_FILE;
      } else if (pathname === FOLDS_ROUTE) {
        file = FOLDS_FILE;
      } else if (pathname === SEP_ROUTE) {
        file = SEP_FILE;
      } else if (pathname === COPY_ROUTE) {
        file = COPY_FILE;
      } else if (pathname === DIFF_WRAP_ROUTE) {
        file = DIFF_WRAP_FILE;
      } else if (pathname === DIFF_THREADS_ROUTE) {
        file = DIFF_THREADS_FILE;
      } else if (pathname === LINE_RANGES_ROUTE) {
        file = LINE_RANGES_FILE;
      } else if (pathname === POPOVER_ROUTE) {
        file = POPOVER_FILE;
      } else if (pathname === SUGGEST_ROUTE) {
        file = SUGGEST_FILE;
      } else if (pathname === BAN_ROUTE) {
        file = BAN_FILE;
      } else if (pathname === TOOLBAR_ROUTE) {
        file = TOOLBAR_FILE;
      } else {
        file = resolveFile(pathname);
      }
      if (!file) {
        res.writeHead(404, { "content-type": "text/plain" }).end("Not found");
        return;
      }
      res.writeHead(200, {
        "content-type": TYPES[path.extname(file)] || "application/octet-stream",
        "cache-control": "no-store",
      });
      fs.createReadStream(file).pipe(res);
    } catch (err) {
      res.writeHead(500, { "content-type": "text/plain" }).end(String(err.message || err));
    }
  })
  .listen(PORT, () => console.log(`Mockups: http://localhost:${PORT}`));
