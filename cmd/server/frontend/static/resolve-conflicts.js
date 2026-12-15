// resolve-conflicts.js — the `conflictResolver` Alpine component on the resolve-conflicts page. The server embeds the
// conflicts as JSON (#resolver-data); this holds the writer's choices and sends the final file contents back.
(() => {
  const csrf = () => (document.cookie.match(/csrf_token=([^;]+)/) || [])[1] || '';
  const CONTEXT = 3; // unchanged lines kept on each side of a hunk

  // A line carries its own newline; the display and the whole-file text must not double it.
  const show = (l) => l.replace(/\r?\n$/, '');

  document.addEventListener('alpine:init', () => {
    Alpine.data('conflictResolver', () => {
      const data = JSON.parse(document.getElementById('resolver-data').textContent);
      const files = data.files.map((f) => ({
        ...f,
        editing: false,
        edited: null,
        // Per hunk: null until picked. A file with no hunk left to choose is resolved from the start.
        picks: (f.chunks || []).filter((c) => c.conflict).map(() => null),
        choice: f.autoChoice || null,
      }));

      return {
        files,
        current: 0,
        message: data.defaultMessage,
        baseBranch: data.baseBranch,
        headBranch: data.headBranch,
        busy: false,
        stale: false,
        error: '',
        show,

        get file() {
          return this.files[this.current];
        },
        get doneCount() {
          return this.files.filter((f) => this.isDone(f)).length;
        },
        get canCommit() {
          return !this.busy && !this.stale && this.doneCount === this.files.length;
        },
        get reason() {
          const left = this.files.length - this.doneCount;
          return left > 0 ? left + ' to go' : '';
        },

        select(i) {
          this.current = i;
        },
        isDone(f) {
          if (f.kind === 'text') return f.edited !== null || f.picks.every((p) => p !== null);
          return f.choice !== null;
        },

        pick(f, ci, choice) {
          f.picks[ci] = choice;
        },
        // Merged text of a file: stable lines, and each hunk as picked. A hunk not picked yet starts as the head's.
        assemble(f) {
          let n = 0;
          let out = '';
          for (const c of f.chunks) {
            if (!c.conflict) {
              out += c.lines.join('');
              continue;
            }
            const res = f.picks[n++] || 'head';
            if (res !== 'base') out += (c.head || []).join('');
            if (res !== 'head') out += (c.base || []).join('');
          }
          return out;
        },
        startEdit(f) {
          f.edited = this.assemble(f);
          f.editing = true;
        },
        discardEdit(f) {
          f.edited = null;
          f.editing = false;
        },

        // The rows the editor shows: context around each hunk with long stable runs collapsed.
        rows(f) {
          const rows = [];
          let n = 0;
          const conflicts = f.chunks.filter((c) => c.conflict).length;
          f.chunks.forEach((c, i) => {
            if (c.conflict) {
              const ci = n++;
              const res = f.picks[ci];
              const picked = res === 'head' ? c.head || [] : res === 'base' ? c.base || [] : res === 'both' ? (c.head || []).concat(c.base || []) : [];
              rows.push({ key: 'h' + i, type: 'hunk', ci, n: ci + 1, total: conflicts, res, head: c.head || [], base: c.base || [], picked });
              return;
            }
            const first = i === 0;
            const last = i === f.chunks.length - 1;
            const lines = c.lines;
            const head = first ? 0 : CONTEXT;
            const tail = last ? 0 : CONTEXT;
            if (lines.length <= head + tail + 1) {
              rows.push({ key: 's' + i, type: 'ctx', lines });
              return;
            }
            if (head) rows.push({ key: 's' + i + 'a', type: 'ctx', lines: lines.slice(0, head) });
            rows.push({ key: 's' + i + 'k', type: 'skip', n: lines.length - head - tail });
            if (tail) rows.push({ key: 's' + i + 'b', type: 'ctx', lines: lines.slice(lines.length - tail) });
          });
          return rows;
        },

        sideIntro(f) {
          if (f.autoChoice) return '';
          return f.kind === 'modify-delete'
            ? 'One branch changed this file and the other deleted it. Keep the file or delete it.'
            : f.kind === 'mode'
              ? 'The branches give this file different modes. Keep one side’s version.'
              : 'A binary file can’t be merged line by line. Keep one side’s version.';
        },
        sideOptions(f) {
          if (f.kind === 'modify-delete') {
            return [
              { value: f.keepSide, title: 'Keep the file, as on the ' + f.keepSide, note: 'Uses the ' + f.keepSide + ' branch’s edited text' },
              { value: 'delete', title: 'Delete the file', note: 'Removes it from the merge' },
            ];
          }
          return [
            { value: 'head', title: 'Use the head’s version', note: this.headBranch + (f.headInfo ? ' · ' + f.headInfo : '') },
            { value: 'base', title: 'Use the base’s version', note: this.baseBranch + (f.baseInfo ? ' · ' + f.baseInfo : '') },
          ];
        },

        resolutions() {
          return this.files.map((f) => {
            if (f.kind === 'text' && !f.autoChoice) return { path: f.path, choice: 'content', content: f.edited !== null ? f.edited : this.assemble(f) };
            return { path: f.path, choice: f.choice };
          });
        },

        async commit() {
          if (!this.canCommit) return;
          this.busy = true;
          this.error = '';
          try {
            const res = await fetch(data.submitUrl, {
              method: 'POST',
              credentials: 'same-origin',
              headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() },
              body: JSON.stringify({ base_sha: data.baseTip, head_sha: data.headTip, message: this.message, resolutions: this.resolutions() }),
            });
            if (res.ok) {
              try {
                sessionStorage.setItem('cz-toast', JSON.stringify({ type: 'success', message: 'Conflicts resolved: merged ' + data.baseBranch + ' into ' + data.headBranch + '.' }));
              } catch (err) {
                /* storage blocked: the page reloads without the toast */
              }
              location.href = data.pullUrl;
              return;
            }
            if (res.status === 409) {
              this.stale = true;
            } else {
              let msg = 'Couldn’t commit the merge.';
              try {
                msg = (await res.json()).error || msg;
              } catch (err) {
                /* not JSON: keep the generic message */
              }
              this.error = msg;
            }
          } catch (err) {
            this.error = 'Couldn’t reach the server. Try again.';
          }
          this.busy = false;
        },
      };
    });
  });
})();
