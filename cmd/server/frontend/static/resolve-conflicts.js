(() => {
  const csrf = () => (document.cookie.match(/csrf_token=([^;]+)/) || [])[1] || '';
  const CONTEXT = 3; // unchanged lines kept on each side of a hunk

  // A line carries its own newline; the display and the whole-file text must not double it.
  const show = (l) => l.replace(/\r?\n$/, '');

  document.addEventListener('alpine:init', () => {
    Alpine.data('conflictResolver', () => {
      const data = JSON.parse(document.getElementById('resolver-data').textContent);
      const restack = data.restack;
      const open = (files) =>
        (files || []).map((f) => ({
          ...f,
          editing: false,
          edited: null,
          picks: (f.chunks || []).filter((c) => c.conflict).map(() => null),
          choice: f.autoChoice || null,
        }));
      const count = (n, one) => n + ' ' + one + (n === 1 ? '' : 's');
      const words = restack
        ? {
            head: { name: 'this commit', title: 'This commit', version: 'this commit’s version', lines: 'this commit’s lines' },
            base: { name: 'base', version: 'the base’s version' },
          }
        : {
            head: { name: 'head', title: 'Head', version: 'the head version', lines: 'the head’s lines' },
            base: { name: 'base', version: 'the base version' },
          };

      return {
        files: open(data.files),
        words,
        // steps are the commits already answered, each with the step it was shown in.
        step: restack ? restack.step : null,
        steps: [],
        current: 0,
        message: data.defaultMessage,
        busy: false,
        leaving: false,
        stale: false,
        error: '',
        show,

        init() {
          if (!restack) return;
          window.addEventListener('beforeunload', (e) => {
            if (!this.leaving && !this.stale && this.touched) e.preventDefault();
          });
        },

        get touched() {
          return this.steps.length > 0 || this.files.some((f) => f.edited !== null || f.picks.some((p) => p !== null) || (f.choice !== null && !f.autoChoice));
        },
        get commits() {
          return this.step.commits;
        },
        get reviewing() {
          return this.step.current < 0;
        },
        get stepTitle() {
          const c = this.commits[this.step.current];
          return c ? 'Commit ' + (this.step.current + 1) + ' of ' + this.commits.length + ' · ' + c.title : '';
        },
        get headLabel() {
          return restack ? (this.commits[this.step.current] || { sha: '' }).sha.slice(0, 7) : data.headBranch;
        },
        get baseLabel() {
          const n = restack ? this.step.current : 0;
          return data.baseBranch + (n > 1 ? ' + commits 1–' + n : n === 1 ? ' + commit 1' : '');
        },
        get settled() {
          return this.commits.filter((c) => c.files);
        },
        get keptCount() {
          return count(this.commits.filter((c) => c.state !== 'dropped').length, 'commit');
        },
        get canContinue() {
          return !this.busy && !this.stale && (this.reviewing || this.doneCount === this.files.length);
        },
        get nextLabel() {
          if (this.reviewing) return this.busy ? 'Restacking…' : 'Restack branch';
          return this.busy ? 'Checking…' : 'Continue';
        },
        get backLabel() {
          const last = this.steps[this.steps.length - 1];
          return last ? 'Back to commit ' + (last.step.current + 1) : '';
        },
        get restackReason() {
          if (this.stale) return 'A branch moved.';
          if (this.reviewing || this.step.blocked) return '';
          return this.reason || 'Nothing is saved yet';
        },
        commitNote(c) {
          return {
            clean: 'Replays cleanly',
            auto: 'Merged automatically',
            resolved: 'Resolved',
            dropped: 'Left out: nothing left to change',
            current: this.step.blocked ? 'Can’t be resolved here' : 'Resolving now',
            pending: 'Not checked yet',
          }[c.state];
        },
        settledFiles(c) {
          const s = this.steps.find((x) => x.sha === c.sha);
          if (!s) return c.files.map((path) => ({ path, how: 'Merged automatically' }));
          return s.files.map((f) => ({ path: f.path, how: this.howSettled(f) }));
        },
        howSettled(f) {
          if (f.edited !== null) return 'Edited by hand';
          if (f.auto) return 'Merged automatically';
          if (f.kind !== 'text') {
            if (f.choice === 'delete') return 'Deleted';
            return f.kind === 'modify-delete' ? 'Kept' : 'Uses ' + words[f.choice].version;
          }
          return [
            ['head', 'this commit'],
            ['base', 'base'],
            ['both', 'both'],
          ]
            .map(([res, label]) => [f.picks.filter((p) => p === res).length, label])
            .filter(([n]) => n)
            .map(([n, label]) => count(n, 'conflict') + ': ' + label)
            .join(', ');
        },

        goTo(step, files) {
          this.step = step;
          this.files = files;
          this.current = 0;
          this.error = '';
          window.scrollTo(0, 0);
        },
        // Later answers depend on this one, so going back drops them.
        back() {
          const s = this.steps.pop();
          this.goTo(s.step, s.files);
        },
        async send(steps, apply) {
          this.busy = true;
          this.error = '';
          try {
            const res = await fetch(data.submitUrl, {
              method: 'POST',
              credentials: 'same-origin',
              headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf() },
              body: JSON.stringify({
                base_sha: data.baseTip,
                from_sha: restack.fromTip,
                head_sha: data.headTip,
                commits: steps.map((s) => ({ sha: s.sha, resolutions: this.resolutions(s.files) })),
                apply,
              }),
            });
            if (res.ok) return await res.json();
            if (res.status === 409) {
              this.stale = true;
            } else {
              const body = await res.json().catch(() => ({}));
              this.error = body.error || 'Couldn’t check the answers.';
            }
          } catch (err) {
            this.error = 'Couldn’t reach the server. Try again.';
          } finally {
            this.busy = false;
          }
          return null;
        },
        async next() {
          if (!this.canContinue) return;
          const answered = { sha: this.commits[this.step.current].sha, step: this.step, files: this.files };
          const step = await this.send([...this.steps, answered], false);
          if (!step) return;
          this.steps.push(answered);
          this.goTo(step, open(step.files));
        },
        async apply() {
          if (!this.canContinue) return;
          if (!(await this.send(this.steps, true))) return;
          this.leaving = true;
          this.busy = true;
          try {
            sessionStorage.setItem('cz-toast', JSON.stringify({ type: 'success', message: 'Conflicts resolved: restacked ' + data.headBranch + ' onto ' + data.baseBranch + '.' }));
          } catch (err) {
            /* storage blocked: the page reloads without the toast */
          }
          location.href = data.pullUrl;
        },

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
          return left > 0 ? left + (left === 1 ? ' file' : ' files') + ' left to resolve' : '';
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
              {
                value: f.keepSide,
                title: 'Keep the file, as ' + (restack && f.keepSide === 'head' ? 'in this commit' : 'on the ' + f.keepSide),
                note: restack ? 'Uses ' + words[f.keepSide].version : 'Uses the ' + f.keepSide + ' branch’s edited text',
              },
              { value: 'delete', title: 'Delete the file', note: restack ? 'Leaves it out of the replayed commit' : 'Removes it from the merge' },
            ];
          }
          return [
            { value: 'head', title: restack ? 'Use this commit’s version' : 'Use the head’s version', note: this.headLabel + (f.headInfo ? ' · ' + f.headInfo : '') },
            { value: 'base', title: 'Use the base’s version', note: this.baseLabel + (f.baseInfo ? ' · ' + f.baseInfo : '') },
          ];
        },

        resolutions(files = this.files) {
          return files.map((f) => {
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
