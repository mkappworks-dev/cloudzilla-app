// upload-files.js — the `uploadFiles` Alpine component on the Upload files page. It keeps the chosen and dropped files
// in a list, and on submit hands them to the form's file input with a file_path field each (the browser drops a file
// name's folders), so the form still posts natively and the server's refusal page replaces this one.
(() => {
  // Mirror service.MaxUploadFiles, MaxUploadFileBytes and MaxUploadBatchBytes; the server stays the authority.
  const MAX_FILES = 100;
  const MAX_FILE = 25 * 1024 * 1024;
  const MAX_BATCH = 100 * 1024 * 1024;

  const csrf = () => (document.cookie.match(/csrf_token=([^;]+)/) || [])[1] || '';

  const plural = (n, one, many) => n + ' ' + (n === 1 ? one : many);

  const size = (bytes) => {
    if (bytes < 1024) return bytes + ' B';
    if (bytes < 1024 * 1024) return Math.max(1, Math.round(bytes / 1024)) + ' KB';
    return (bytes / (1024 * 1024)).toFixed(1) + ' MB';
  };

  const readEntries = (reader) => new Promise((resolve, reject) => reader.readEntries(resolve, reject));
  const entryFile = (entry) => new Promise((resolve, reject) => entry.file(resolve, reject));

  // walk collects the files under a dropped entry with their paths from the drop, stopping one past the limit so a
  // huge folder isn't read whole just to be refused.
  const walk = async (entry, out) => {
    if (out.length > MAX_FILES) return;
    if (entry.isFile) {
      out.push({ file: await entryFile(entry), rel: entry.fullPath.replace(/^\/+/, '') });
      return;
    }
    if (!entry.isDirectory) return;
    const reader = entry.createReader();
    for (let batch = await readEntries(reader); batch.length; batch = await readEntries(reader)) {
      for (const child of batch) await walk(child, out);
    }
  };

  document.addEventListener('alpine:init', () => {
    Alpine.data('uploadFiles', (opts) => ({
      target: opts.target,
      files: [],
      folder: '',
      dragging: false,
      problem: '',
      busy: false,
      checked: false,
      seq: 0,
      replaced: [],
      unchecked: false,
      lookup: 0,
      lookupTimer: 0,

      init() {
        this.folder = this.$refs.folder.value;
        this.$watch('folder', () => this.findReplaced());
      },

      get prefix() {
        const folder = this.folder.trim().replace(/^\/+|\/+$/g, '');
        return folder ? folder + '/' : '';
      },
      dest(f) {
        return this.prefix + f.rel;
      },
      size,
      get total() {
        return this.files.reduce((n, f) => n + f.file.size, 0);
      },
      get summary() {
        const n = this.files.filter((f) => this.replaces(f)).length;
        const parts = [plural(this.files.length, 'file', 'files'), size(this.total)];
        if (n) parts.push(plural(n, 'replaces an existing file', 'replace existing files'));
        if (this.unchecked) parts.push('couldn’t check for existing files');
        return parts.join(' · ');
      },
      replaces(f) {
        return this.replaced.includes(this.dest(f));
      },

      // findReplaced asks which listed paths are files on the branch already; only the latest answer counts.
      findReplaced() {
        const lookup = ++this.lookup;
        // Read now: called from a row's Remove button, $root is gone once that row leaves the page.
        const url = this.$root.dataset.checkUrl;
        clearTimeout(this.lookupTimer);
        this.lookupTimer = setTimeout(async () => {
          if (!this.files.length || this.files.length > MAX_FILES) return;
          let replaced = null;
          try {
            const res = await fetch(url, {
              method: 'POST',
              headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() },
              body: JSON.stringify({ paths: this.files.map((f) => this.dest(f)) }),
            });
            if (res.ok) replaced = (await res.json()).replaced || [];
          } catch (err) {
            // Reported as unchecked below.
          }
          if (lookup !== this.lookup) return;
          this.unchecked = !replaced;
          this.replaced = replaced || [];
        }, 200);
      },
      get placeholder() {
        const n = this.files.length;
        if (n === 1) return 'Add ' + this.files[0].rel.split('/').pop();
        return n ? 'Add ' + n + ' files' : 'Add files';
      },
      get buttonText() {
        const n = this.files.length;
        return (this.target === 'branch' ? 'Propose ' : 'Commit ') + (n ? plural(n, 'file', 'files') : 'files');
      },

      add(list) {
        for (const { file, rel } of list) this.files.push({ key: ++this.seq, file, rel: rel || file.name });
        this.check();
        this.findReplaced();
      },
      pick(event, folder) {
        this.add([...event.target.files].map((file) => ({ file, rel: folder ? file.webkitRelativePath : '' })));
        event.target.value = '';
      },
      async drop(event) {
        this.dragging = false;
        // Entries must be taken before the first await: the drop's data store closes with the event.
        const entries = [...(event.dataTransfer.items || [])]
          .map((item) => item.webkitGetAsEntry && item.webkitGetAsEntry())
          .filter(Boolean);
        if (!entries.length) {
          this.add([...event.dataTransfer.files].map((file) => ({ file })));
          return;
        }
        const out = [];
        try {
          for (const entry of entries) await walk(entry, out);
        } catch (err) {
          this.problem = 'The dropped folder couldn’t be read. Choose it with Choose folder instead.';
          return;
        }
        this.add(out);
      },
      remove(i) {
        this.files.splice(i, 1);
        this.check();
        this.findReplaced();
      },
      clear() {
        this.files = [];
        this.check();
      },

      // check states the first limit the list breaks, as the server would refuse it.
      check() {
        const n = this.files.length;
        const big = this.files.filter((f) => f.file.size > MAX_FILE).map((f) => this.dest(f));
        const seen = new Set();
        const twice = new Set();
        for (const f of this.files) {
          const d = this.dest(f);
          if (seen.has(d)) twice.add(d);
          seen.add(d);
        }
        if (n > MAX_FILES) this.problem = 'Choose at most ' + MAX_FILES + ' files: ' + n + ' are listed.';
        else if (big.length) this.problem = big.join(', ') + (big.length === 1 ? ' is' : ' are') + ' larger than 25 MB.';
        else if (this.total > MAX_BATCH) this.problem = 'The files add up to ' + size(this.total) + '; the limit is 100 MB.';
        else if (twice.size) this.problem = [...twice].join(', ') + ' ' + (twice.size === 1 ? 'is' : 'are') + ' listed twice.';
        else this.problem = '';
        return !this.problem;
      },

      async submit(event) {
        if (this.checked) {
          this.checked = false;
          this.busy = true;
          return;
        }
        event.preventDefault();
        if (this.busy || !this.files.length || !this.check()) {
          this.$nextTick(() => this.problem && this.$root.scrollIntoView({ block: 'nearest' }));
          return;
        }
        const form = this.$root;
        const list = new DataTransfer();
        this.files.forEach((f) => list.items.add(f.file));
        this.$refs.file.files = list.files;
        this.$refs.paths.replaceChildren(
          ...this.files.map((f) => Object.assign(document.createElement('input'), { type: 'hidden', name: 'file_path', value: f.rel })),
        );
        this.busy = true;
        try {
          const body = (await new Response(new FormData(form)).blob()).size;
          if (body > opts.maxBody) {
            this.problem = 'The form adds up to ' + size(body) + '; the limit is ' + size(opts.maxBody) + '.';
            return;
          }
        } finally {
          this.busy = false;
        }
        this.checked = true;
        form.requestSubmit();
      },
    }));
  });
})();
