// kanban.js — Alpine components for the project board.
//
// The board root declares x-data="kanbanBoard" with data-owner, data-repo-name,
// data-project-id and data-can-write. Cards carry data-drag="kanban-card" and
// data-card-id; columns carry data-drop="kanban-column", data-column-id and a
// [data-cards] list. Cards that open the card dialog carry data-card-open and
// data-card-json; a click anywhere on one opens it, and its title is the
// data-card-open-trigger button keyboard users reach. The button doesn't cover
// the card, since Firefox won't start a drag from a button. Each column's "+ Add item" button carries data-add-card and
// data-column-name.
//
// The dialog creates a card in one POST, or shows a card whose fields a writer edits and
// saves one at a time through PATCH .../fields.
document.addEventListener('alpine:init', () => {
  const projectURL = (el, path) => {
    const root = el.closest('[data-project-id]');
    return `/api/repos/${root.dataset.owner}/${root.dataset.repoName}/projects/${root.dataset.projectId}${path}`;
  };

  const REQUEST_TIMEOUT_MS = 30000;

  const timeoutSignal = () => {
    if (AbortSignal.timeout) return AbortSignal.timeout(REQUEST_TIMEOUT_MS);
    const c = new AbortController();
    setTimeout(() => c.abort(), REQUEST_TIMEOUT_MS);
    return c.signal;
  };

  // The body is read inside the try because the timeout also aborts a hung body stream; the
  // reply's json() then parses the buffered text, so it cannot fail on the timeout later.
  const send = async (method, url, body) => {
    const csrf = (document.cookie.match(/csrf_token=([^;]+)/) || [])[1] || '';
    try {
      const r = await fetch(url, {
        method,
        headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
        body: body === undefined ? undefined : JSON.stringify(body),
        signal: timeoutSignal(),
      });
      const text = await r.text();
      if (!r.ok) {
        let detail = '';
        try {
          detail = JSON.parse(text).error;
        } catch (_) {}
        throw new Error(detail || 'Request failed (' + r.status + ')');
      }
      return { json: async () => JSON.parse(text) };
    } catch (err) {
      if (err.name === 'TimeoutError' || err.name === 'AbortError') throw new Error('The request timed out.');
      throw err;
    }
  };

  // x-show reveals an element on a later animation frame than $nextTick, so focus retries
  // until the element is displayed.
  const focusWhenShown = (el, tries = 5) => {
    if (!el) return;
    el.focus();
    if (document.activeElement !== el && tries > 0) requestAnimationFrame(() => focusWhenShown(el, tries - 1));
  };

  const LIST_EDGE = 12;
  const LIST_MIN_ROOM = 160;
  const LIST_MAX_HEIGHT = 288;
  const SAVED_STATUS_MS = 2000;
  const HEX_COLOR = /^#[0-9a-fA-F]{6}$/;
  const DESCRIPTION_ID = 'card-description';

  const FIELDS = ['title', 'description', 'assignees', 'labels', 'due', 'link'];
  const blankField = () => ({ editing: false, saving: false, status: '', error: '', timer: null });

  const blankSaved = () => ({
    title: '',
    description: '',
    descriptionHTML: '',
    dueDate: '',
    assignees: [],
    labels: [],
    link: null,
  });

  const blankEditor = () => ({
    mode: 'create',
    id: null,
    columnID: null,
    column: '',
    // Drafts: the create form's fields, and in edit mode what a field shows while it is edited.
    title: '',
    dueDate: '',
    assignees: [],
    labels: [],
    link: null,
    saved: blankSaved(),
    fields: Object.fromEntries(FIELDS.map((f) => [f, blankField()])),
    lastEdited: '',
    // Close was asked for while a field saved; the dialog closes once every save has succeeded.
    closeWhenSaved: false,
    error: '',
    notice: '',
    busy: false,
    confirm: '',
  });

  const linkFromJSON = (kind, id, number, title, state) => (kind ? { kind, id, number, title, state } : null);

  // savedFromResponse reads the PATCH .../fields reply, which describes the whole card.
  const savedFromResponse = (card) => ({
    title: card.title,
    description: card.note,
    descriptionHTML: card.description_html || '',
    dueDate: card.due_date ? card.due_date.slice(0, 10) : '',
    assignees: card.assignees || [],
    labels: (card.labels || []).map((l) => ({ id: l.id, name: l.name, color: HEX_COLOR.test(l.color) ? l.color : '' })),
    link: card.issue_id
      ? linkFromJSON('issue', card.issue_id, card.issue_number, card.issue_title, card.issue_state)
      : linkFromJSON(card.pull_id ? 'pull' : '', card.pull_id, card.pull_number, card.pull_title, card.pull_state),
  });

  const sameSet = (a, b) => a.length === b.length && a.every((v) => b.includes(v));

  Alpine.data('kanbanBoard', () => ({
    dragged: null,
    // Where the dragged card came from, until it is dropped.
    dragHome: null,
    opener: null,
    editor: blankEditor(),
    // Outlives the editor object: a request started before the dialog was reopened still counts.
    inflight: false,
    // The card was changed server-side while the dialog stayed open, so the board behind it is stale.
    changed: false,
    // Says where a card landed, for the board's live region.
    moved: '',
    // Position writes run one after another: each is absolute, so two sent at once could land in the wrong order.
    moves: Promise.resolve(),
    // The column a phone shows (boardStagePicker); every column shows from sm up.
    stage: '',

    // The board element for methods a nested component calls: there $root is that component's own root.
    boardEl: null,

    init() {
      this.boardEl = this.$root;
      const ids = Array.from(this.$root.querySelectorAll('[data-stage]'), (b) => b.dataset.stage);
      if (!ids.length) return;
      let saved = null;
      try {
        saved = sessionStorage.getItem(this.stageKey);
      } catch (_) {}
      this.pickStage(ids.includes(saved) ? saved : ids[0]);
    },

    // Per tab, so the stage survives the reload that follows a card or column change.
    get stageKey() {
      return 'cz-board-stage-' + this.boardEl.dataset.projectId;
    },

    pickStage(id) {
      this.stage = id;
      try {
        sessionStorage.setItem(this.stageKey, id);
      } catch (_) {}
      this.$nextTick(() => {
        if (!window.czScrollStripCenter) return;
        // Staging stacks the columns below sm, so the board's edge fade is marked again once it has.
        window.czScrollStripCenter(this.$refs.columns);
      });
    },

    get canWrite() {
      return this.$root.dataset.canWrite === 'true';
    },

    get heading() {
      if (this.editor.mode === 'create') return 'New card in ' + this.editor.column;
      return this.editor.saved.title;
    },

    get titleHint() {
      if (!this.editor.link) return 'Required, unless you link an issue or pull request.';
      if (!this.editor.title.trim()) {
        return 'Without a title the card shows the linked item, and the other details are not saved.';
      }
      return '';
    },

    get linkURL() {
      const link = this.editor.link;
      if (!link) return null;
      const { owner, repoName } = this.$root.dataset;
      const kind = link.kind === 'pull' ? 'pulls' : 'issues';
      return `/${encodeURIComponent(owner)}/${encodeURIComponent(repoName)}/${kind}/${Number(link.number)}`;
    },

    get canSubmit() {
      const e = this.editor;
      return e.mode === 'create' && !e.busy && !this.inflight && (e.title.trim() !== '' || e.link !== null);
    },

    get anySaving() {
      return FIELDS.some((f) => this.editor.fields[f].saving);
    },

    // The dialog stays open while a field saves, so its error has somewhere to show.
    get closeBlocked() {
      return this.editor.busy || this.anySaving;
    },

    get anyEditing() {
      return FIELDS.some((f) => this.editor.fields[f].editing);
    },

    // A card keeps an assignee who left the repo; the dropdown no longer offers them, so the
    // assignee dropdown lists them separately and they stay removable.
    get staleAssignees() {
      const listed = new Set(
        Array.from(this.$root.querySelectorAll('[data-card-people] [role=option]:not([data-stale])'), (o) => o.dataset.value),
      );
      return this.editor.saved.assignees.filter((a) => !listed.has(String(a.id)));
    },

    fieldStatus(name) {
      const f = this.editor.fields[name];
      if (f.error) return f.error;
      if (f.status === 'saving') return 'Saving…';
      if (f.status === 'saved') return 'Saved';
      return '';
    },

    // Assignees and labels save when their dropdown closes, the due date and the link when picked; the title and
    // description wait for their Save.
    get saveSummary() {
      const fields = this.editor.fields;
      if (this.anySaving) return 'Saving…';
      if (FIELDS.some((f) => fields[f].error)) return 'A change was not saved.';
      if (fields.title.editing || fields.description.editing) return 'Not saved until you press Save.';
      if (this.pendingChoice) return 'Saved when you close the list.';
      return this.changed ? 'All changes saved.' : 'Each change is saved as you make it.';
    },

    get pendingChoice() {
      const e = this.editor;
      return ['assignees', 'labels'].some((f) => !sameSet(e[f].map(Number), e.saved[f].map((v) => v.id)));
    },

    dueLabel(iso) {
      const d = iso && window.CzDate ? CzDate.parseISODate(iso) : null;
      return d ? CzDate.formatShort(d) : iso;
    },

    onCardClick(e) {
      const card = e.target.closest('[data-card-open]');
      // The assignee list opens in place, not the card's dialog.
      if (card && !e.target.closest('details')) this.openEdit(card);
    },

    openCreate(button) {
      if (!this.canWrite) return;
      this.setDescription('');
      this.show(button, {
        ...blankEditor(),
        columnID: Number(button.dataset.addCard),
        column: button.dataset.columnName,
      });
    },

    openEdit(li) {
      const c = JSON.parse(li.dataset.cardJson);
      const editor = {
        ...blankEditor(),
        mode: 'edit',
        id: c.id,
        column: c.column,
        saved: {
          title: c.title,
          description: c.description,
          descriptionHTML: c.description_html,
          dueDate: c.due_date,
          assignees: c.assignees,
          labels: c.labels,
          link: linkFromJSON(c.link_kind, c.link_id, c.link_number, c.link_title, c.link_state),
        },
      };
      for (const f of FIELDS) this.resetDraft(editor, f);
      this.show(li.querySelector('[data-card-open-trigger]') || li, editor);
    },

    show(opener, state) {
      this.editor = state;
      this.opener = opener;
      const dialog = this.$refs.cardDialog;
      if (!dialog.open) dialog.showModal();
      this.$nextTick(() => {
        if (state.mode === 'create') focusWhenShown(this.$refs.cardTitle);
        else focusWhenShown(this.canWrite ? this.$refs.titleEditButton : this.$refs.cardClose);
      });
    },

    // close saves a dropdown left open first, as closing its popover would, and then waits for
    // that save: the dialog closes when it succeeds and stays open on its error.
    close() {
      if (this.closeBlocked) return;
      this.commitOpenDropdowns();
      if (this.anySaving) {
        this.editor.closeWhenSaved = true;
        return;
      }
      this.$refs.cardDialog.close();
    },

    // commitOpenDropdowns closes any open dropdown, whose multiselect-closed starts its save
    // synchronously; a click outside it would close it only after this click's own handler.
    commitOpenDropdowns() {
      for (const el of this.$refs.cardDialog.querySelectorAll('[x-data="multiSelect"]')) {
        const dropdown = Alpine.$data(el);
        if (dropdown.open) dropdown.close(false);
      }
    },

    // Escape (keydown, or the cancel event where keydown is not the trigger) backs out of a field
    // edited in place, then the delete/convert confirmation, and never closes the dialog
    // mid-request. Popovers and the picker list stop their own Escape before it gets here.
    onEscape(e) {
      if (this.closeBlocked) {
        e.preventDefault();
        return;
      }
      const field = this.editingField(e.target);
      if (field) {
        e.preventDefault();
        this.cancelField(field);
      } else if (this.editor.confirm) {
        e.preventDefault();
        this.cancelConfirm();
      }
    },

    // editingField is the field Escape cancels: the one holding focus, else the last one opened.
    editingField(target) {
      const open = FIELDS.filter((f) => this.editor.fields[f].editing);
      if (!open.length) return '';
      const el = target && target.closest ? target.closest('[data-card-field]') : null;
      if (el && open.includes(el.dataset.cardField)) return el.dataset.cardField;
      return open.includes(this.editor.lastEdited) ? this.editor.lastEdited : open[0];
    },

    // Closing drops a field edited in place without saving it.
    onDialogClosed() {
      if (this.changed) {
        window.location.reload();
        return;
      }
      if (this.opener && this.opener.isConnected) this.opener.focus();
      this.opener = null;
    },

    descriptionTextarea() {
      return document.getElementById(DESCRIPTION_ID);
    },

    // setDescription fills the shared markdown editor and shows its Write tab with an empty preview.
    setDescription(text) {
      const ta = this.descriptionTextarea();
      if (!ta) return;
      ta.value = text;
      const ed = ta.closest('[data-md-editor]');
      const write = ed.querySelector('[data-md-tab="write"]');
      if (write.getAttribute('aria-selected') !== 'true') write.click();
      const preview = document.getElementById(DESCRIPTION_ID + '-preview');
      if (preview) preview.replaceChildren();
    },

    resetDraft(editor, name) {
      const s = editor.saved;
      if (name === 'title') editor.title = s.title;
      else if (name === 'assignees') editor.assignees = s.assignees.map((a) => String(a.id));
      else if (name === 'labels') editor.labels = s.labels.map((l) => String(l.id));
      else if (name === 'due') editor.dueDate = s.dueDate;
      else if (name === 'link') editor.link = s.link;
    },

    editButton(name) {
      return this.$refs[name + 'EditButton'];
    },

    editField(name) {
      const e = this.editor;
      if (!this.canWrite || e.mode !== 'edit' || e.busy || e.fields[name].saving) return;
      const f = e.fields[name];
      f.editing = true;
      f.error = '';
      e.lastEdited = name;
      this.resetDraft(e, name);
      if (name === 'title') this.$nextTick(() => focusWhenShown(this.$refs.titleEdit));
      if (name === 'description') {
        this.setDescription(e.saved.description);
        this.$nextTick(() => focusWhenShown(this.descriptionTextarea()));
      }
      if (name === 'link') this.$nextTick(() => focusWhenShown(document.getElementById('card-link-input')));
    },

    cancelField(name) {
      const e = this.editor;
      const f = e.fields[name];
      if (f.saving) return;
      f.editing = false;
      f.error = '';
      this.resetDraft(e, name);
      this.$nextTick(() => focusWhenShown(this.editButton(name)));
    },

    // finishEdit closes a field edited in place once its save is done.
    finishEdit(name) {
      this.editor.fields[name].editing = false;
      this.$nextTick(() => focusWhenShown(this.editButton(name)));
    },

    saveTitle() {
      const e = this.editor;
      const title = e.title.trim();
      if (!title) {
        e.fields.title.error = 'A title is required.';
        return;
      }
      if (title === e.saved.title) return this.finishEdit('title');
      this.saveField('title', { title }, () => this.finishEdit('title'));
    },

    saveDescription() {
      const ta = this.descriptionTextarea();
      const text = ta ? ta.value : '';
      if (text === this.editor.saved.description) return this.finishEdit('description');
      this.saveField('description', { description: text }, () => this.finishEdit('description'));
    },

    // commitField saves a dropdown or the due date when the user is done choosing; the value
    // comes with the event because x-model catches up a tick later.
    commitField(name, value) {
      const e = this.editor;
      if (!this.canWrite || e.mode !== 'edit') return;
      const s = e.saved;
      if (name === 'assignees') {
        const ids = value.map(Number);
        if (sameSet(ids, s.assignees.map((a) => a.id))) return;
        this.saveField(name, { assignee_ids: ids });
      } else if (name === 'labels') {
        const ids = value.map(Number);
        if (sameSet(ids, s.labels.map((l) => l.id))) return;
        this.saveField(name, { label_ids: ids });
      } else if (name === 'due') {
        if (value === s.dueDate) return;
        this.saveField(name, { due_date: value || null });
      }
    },

    // saveField sends one field and, on success, takes only that field from the reply: a reply
    // to another field's save that lands later must not roll this one back.
    async saveField(name, body, onSaved) {
      const editor = this.editor;
      const f = editor.fields[name];
      if (f.saving) return;
      if (!this.canWrite || editor.busy) {
        // The choice was not saved, so the control must not keep showing it.
        if (!f.editing) this.resetDraft(editor, name);
        return;
      }
      clearTimeout(f.timer);
      f.saving = true;
      f.status = 'saving';
      f.error = '';
      try {
        const r = await send('PATCH', projectURL(this.$root, `/cards/${editor.id}/fields`), body);
        this.changed = true;
        const card = savedFromResponse(await r.json());
        if (name === 'description') {
          editor.saved.description = card.description;
          editor.saved.descriptionHTML = card.descriptionHTML;
        } else {
          const key = { title: 'title', assignees: 'assignees', labels: 'labels', due: 'dueDate', link: 'link' }[name];
          editor.saved[key] = card[key];
          this.resetDraft(editor, name);
        }
        f.saving = false;
        f.status = 'saved';
        f.timer = setTimeout(() => {
          if (f.status === 'saved') f.status = '';
        }, SAVED_STATUS_MS);
        if (onSaved && this.editor === editor) onSaved();
      } catch (err) {
        f.saving = false;
        f.status = '';
        f.error = err.message;
        // A field edited in place keeps the typed text to retry; the others show the stored value again.
        if (!f.editing) this.resetDraft(editor, name);
        // Stay open on the error.
        editor.closeWhenSaved = false;
      }
      this.closeIfSaved(editor);
    },

    closeIfSaved(editor) {
      if (!editor.closeWhenSaved || FIELDS.some((n) => editor.fields[n].saving)) return;
      editor.closeWhenSaved = false;
      if (this.editor === editor) this.$refs.cardDialog.close();
    },

    pickLink(link) {
      const e = this.editor;
      if (e.mode === 'create') {
        e.link = link;
        this.$nextTick(() => focusWhenShown(this.$refs.linkClear));
        return;
      }
      const body = { issue_id: link.kind === 'issue' ? link.id : null, pull_id: link.kind === 'pull' ? link.id : null };
      e.link = link;
      e.fields.link.editing = false;
      this.saveField('link', body, () => this.$nextTick(() => focusWhenShown(this.$refs.linkAnchor)));
    },

    clearLink() {
      const e = this.editor;
      if (e.mode === 'create') {
        e.link = null;
        this.$nextTick(() => focusWhenShown(document.getElementById('card-link-input')));
        return;
      }
      e.link = null;
      e.fields.link.editing = false;
      this.saveField('link', { issue_id: null, pull_id: null }, () =>
        this.$nextTick(() => focusWhenShown(document.getElementById('card-link-input'))),
      );
    },

    body() {
      const e = this.editor;
      const ta = this.descriptionTextarea();
      const body = {
        title: e.title.trim(),
        description: ta ? ta.value : '',
        due_date: e.dueDate || '',
        assignee_ids: e.assignees.map(Number),
        label_ids: e.labels.map(Number),
      };
      if (e.link) body[e.link.kind === 'pull' ? 'pull_id' : 'issue_id'] = e.link.id;
      return body;
    },

    // afterSteps keeps the dialog open instead of reloading the page.
    async run(steps, afterSteps) {
      if (this.editor.busy || this.inflight) return;
      const editor = this.editor;
      this.inflight = true;
      editor.busy = true;
      editor.error = '';
      editor.notice = '';
      try {
        for (const step of steps) await step();
        if (!afterSteps) {
          window.location.reload();
          return;
        }
        afterSteps();
        editor.busy = false;
        this.inflight = false;
      } catch (err) {
        // A reopened dialog has a fresh editor; the old request's failure is not its error.
        if (this.editor === editor) {
          editor.error = err.message;
          editor.busy = false;
        }
        this.inflight = false;
      }
    },

    // submit creates a card; in edit mode each field saves on its own.
    submit() {
      if (!this.canWrite || !this.canSubmit) return;
      const e = this.editor;
      // A title-less card is a plain linked card, whose face shows only the linked item.
      const payload = e.title.trim()
        ? this.body()
        : { [e.link.kind === 'pull' ? 'pull_id' : 'issue_id']: e.link.id };
      return this.run([() => send('POST', projectURL(this.$root, '/cards'), { column_id: e.columnID, ...payload })]);
    },

    // ask swaps the footer for an inline confirmation of a convert or delete. A dropdown left
    // open is saved first, and the action waits: it is refused until every field save is done.
    ask(action) {
      if (!this.canWrite) return;
      this.commitOpenDropdowns();
      if (this.actionBlocked(action)) return;
      this.editor.error = '';
      this.editor.notice = '';
      this.editor.confirm = action;
      this.$nextTick(() => focusWhenShown(action === 'convert' ? this.$refs.confirmConvert : this.$refs.confirmDelete));
    },

    // Convert copies the stored card, so it also waits for fields edited in place.
    actionBlocked(action) {
      return this.anySaving || (action === 'convert' && this.anyEditing);
    },

    cancelConfirm() {
      const action = this.editor.confirm;
      this.editor.confirm = '';
      this.$nextTick(() => focusWhenShown(action === 'convert' ? this.$refs.convertButton : this.$refs.deleteButton));
    },

    // Every field is saved on its own and Convert is disabled while one is edited or saving, so
    // the new issue gets the stored card. The dialog stays open on the new link; the page behind
    // it reloads when the dialog closes.
    convertCard() {
      if (!this.canWrite || this.editor.confirm !== 'convert') return;
      this.commitOpenDropdowns();
      if (this.actionBlocked('convert')) return;
      const editor = this.editor;
      let card = null;
      return this.run(
        [
          async () => {
            const r = await send('POST', projectURL(this.$root, `/cards/${editor.id}/convert`));
            this.changed = true;
            card = await r.json().catch(() => null);
          },
        ],
        () => this.showConverted(editor, card),
      );
    },

    showConverted(editor, card) {
      // The issue exists but its details are unreadable: a reload shows the card as linked.
      if (!card || !card.issue_id) {
        window.location.reload();
        return;
      }
      editor.saved.link = linkFromJSON('issue', card.issue_id, card.issue_number, card.issue_title, card.issue_state);
      editor.link = editor.saved.link;
      editor.confirm = '';
      editor.notice = `Issue #${card.issue_number} created and linked`;
      this.$nextTick(() => focusWhenShown(this.$refs.linkAnchor));
    },

    deleteCard() {
      if (!this.canWrite || this.editor.confirm !== 'delete') return;
      this.commitOpenDropdowns();
      if (this.actionBlocked('delete')) return;
      return this.run([() => send('DELETE', projectURL(this.$root, `/cards/${this.editor.id}`))]);
    },

    onDragStart(e) {
      const t = e.target.closest('[data-drag="kanban-card"]');
      if (!t) return;
      if (this.$root.hasAttribute('data-filtering')) {
        e.preventDefault();
        return;
      }
      this.dragged = t;
      this.dragHome = { list: t.parentElement, before: t.nextElementSibling };
      if (e.dataTransfer) e.dataTransfer.effectAllowed = 'move';
      // The browser draws the drag preview from the card once this event ends, so it turns into the outline after that.
      setTimeout(() => t.toggleAttribute('data-dragging', this.dragged === t));
    },

    // The outline stands where the card would land. Between two columns it stays put, and a drop there counts too.
    onDragOver(e) {
      if (!this.dragged || !e.target.closest('[data-board-columns]')) return;
      e.preventDefault();
      const col = e.target.closest('[data-drop="kanban-column"]');
      if (!col) return;
      const list = col.querySelector('[data-cards]');
      const before =
        Array.from(list.children).find((c) => {
          const r = c.getBoundingClientRect();
          return c !== this.dragged && e.clientY < r.top + r.height / 2;
        }) || null;
      if (this.dragged.parentElement !== list || this.dragged.nextElementSibling !== before) list.insertBefore(this.dragged, before);
    },

    onDrop(e) {
      const card = this.dragged;
      if (!card || !e.target.closest('[data-board-columns]')) return;
      e.preventDefault();
      const home = this.dragHome;
      this.dragHome = null;
      const before = card.nextElementSibling;
      if (card.parentElement === home.list && before === home.before) return;
      return this.placeCard(card, card.closest('[data-drop="kanban-column"]'), before);
    },

    // Runs after a drop too; without one (Escape, or a drop off the board) the card goes back.
    onDragEnd() {
      const card = this.dragged;
      if (!card) return;
      if (this.dragHome) this.dragHome.list.insertBefore(card, this.dragHome.before);
      card.removeAttribute('data-dragging');
      this.dragged = this.dragHome = null;
    },

    // The keyboard and touch twin of dragging: the card's Move menu names the target column.
    moveCard(item, columnID) {
      const col = this.boardEl.querySelector(`[data-drop="kanban-column"][data-column-id="${columnID}"]`);
      const card = item.closest('[data-drag="kanban-card"]');
      if (!col || !card || card.closest('[data-drop="kanban-column"]') === col) return;
      const placed = this.placeCard(card, col);
      this.refocus(card);
      return placed;
    },

    // Moving the node drops focus, and the next move starts from the same button. On a phone the card may have gone to
    // a stage that is not shown; focus then goes to the stage picker, which leads there. A drop with the mouse skips
    // this: focusing the card could scroll the page.
    refocus(card) {
      const trigger = card.querySelector('[data-card-menu-trigger]');
      const target = trigger.getClientRects().length ? trigger : this.boardEl.querySelector(`[data-stage="${this.stage}"]`);
      if (target) target.focus();
    },

    // Up and down step over the cards a filter hides, so every step shows.
    reorderCard(item, where) {
      const card = item.closest('[data-drag="kanban-card"]');
      const cards = Array.from(card.parentElement.children);
      const shown = cards.filter((c) => !c.hidden);
      const i = shown.indexOf(card);
      let before = null;
      if (where === 'top') before = cards[0];
      else if (where === 'up') before = shown[i - 1];
      else if (where === 'down') before = shown[i + 1].nextElementSibling;
      const placed = this.placeCard(card, card.closest('[data-drop="kanban-column"]'), before);
      this.refocus(card);
      return placed;
    },

    // placeCard puts the card before another one, or last in the column.
    async placeCard(card, col, before = null) {
      const list = col.querySelector('[data-cards]') || col;
      list.insertBefore(card, before);
      this.boardEl.dispatchEvent(new CustomEvent('board-changed'));
      const cards = Array.from(list.querySelectorAll('[data-drag="kanban-card"]'));
      const position = cards.indexOf(card);
      const column = col.querySelector('h2 span').textContent;
      this.moved = `Card moved to position ${position + 1} of ${cards.length} in ${column}`;
      // The card dialog reads its column from here.
      if (card.dataset.cardJson) card.dataset.cardJson = JSON.stringify({ ...JSON.parse(card.dataset.cardJson), column });
      const url = projectURL(this.boardEl, `/cards/${card.dataset.cardId}`);
      const move = this.moves.then(() => send('PATCH', url, { column_id: Number(col.dataset.columnId), position }));
      this.moves = move.catch(() => {});
      try {
        await move;
      } catch (err) {
        console.error('kanban move failed:', err);
        window.alert('Could not move card (' + err.message + '). Reloading.');
        window.location.reload();
      }
    },
  }));

  // A card's actions menu. It sits inside kanbanBoard, whose moveCard and reorderCard its items call.
  Alpine.data('cardMenu', () => ({
    moveOpen: false,
    // The moves that would change nothing. Top and bottom are the column's own; up and down count shown cards only.
    stuck: {},
    // The card's column when the menu opened: a move does not reload the page, so the server's answer goes stale.
    columnID: '',
    menuStyle: '',

    toggle() {
      this.moveOpen = !this.moveOpen;
      if (!this.moveOpen) return;
      const card = this.$root.closest('[data-drag="kanban-card"]');
      this.columnID = card.closest('[data-drop="kanban-column"]').dataset.columnId;
      const cards = Array.from(card.parentElement.children);
      const shown = cards.filter((c) => !c.hidden);
      this.stuck = { top: cards[0] === card, up: shown[0] === card, down: shown.at(-1) === card, bottom: cards.at(-1) === card };
      const r = this.$refs.trigger.getBoundingClientRect();
      const below = window.innerHeight - r.bottom - LIST_EDGE;
      const above = r.top - LIST_EDGE;
      const up = below < LIST_MAX_HEIGHT && above > below;
      this.menuStyle =
        `position:fixed;right:${document.documentElement.clientWidth - r.right}px;max-height:${up ? above : below}px;` +
        (up ? `bottom:${window.innerHeight - r.top + 4}px` : `top:${r.bottom + 4}px`);
    },

    // The menu is fixed, so a scroll would leave it behind its card; its own scroll keeps it open.
    onScroll(e) {
      if (this.moveOpen && !this.$refs.menu.contains(e.target)) this.moveOpen = false;
    },
  }));

  // The board filter. Search, Assignee, Label and Type narrow every column at once, in the browser, over the cards the
  // page already holds. A card must match every menu that is set, and any one of the choices in a menu. The state is the
  // URL hash (#q=assignee:daisy label:bug type:pull text), so a filtered board can be shared. Dragging is paused while
  // a filter is active: a drop position counts the whole column, which a filtered column hides.
  Alpine.data('boardFilter', () => ({
    options: { assignees: [], labels: [] },
    text: '',
    draft: '',
    assignee: [],
    label: [],
    kind: '',
    menu: '',
    total: 0,
    shown: 0,
    announce: '',
    cards: [],

    init() {
      try {
        this.options = JSON.parse(this.$el.dataset.options || '{}');
      } catch (_) {}
      this.board = this.$el.closest('[data-project-id]');
      this.readHash();
      this.apply();
      window.addEventListener('hashchange', () => {
        this.readHash();
        this.apply();
      });
      this.board.addEventListener('board-changed', () => this.apply());
    },

    get filtering() {
      return !!(this.text || this.assignee.length || this.label.length || this.kind);
    },

    get chips() {
      const c = [];
      this.assignee.forEach((a) => c.push({ key: 'assignee', value: a, text: a === '-' ? 'no:assignee' : 'assignee:' + a }));
      this.label.forEach((l) => c.push({ key: 'label', value: l, text: 'label:' + l }));
      if (this.kind) c.push({ key: 'kind', value: this.kind, text: 'type:' + this.kind });
      return c;
    },

    // An active value no card carries (a typo in #q=label:bgu) is listed first, ticked, so it can be seen and unticked.
    menuOptions(key) {
      const missing = (known) =>
        this[key].filter((v) => !known.some((o) => o.value === v)).map((v) => ({ value: v, label: v + ' (not on this board)' }));
      if (key === 'assignee') {
        const known = [{ value: '-', label: 'Unassigned' }].concat(this.options.assignees.map((a) => ({ value: a, label: a })));
        return missing(known).concat(known);
      }
      if (key === 'label') {
        const known = this.options.labels.map((l) => ({ value: l.name, label: l.name, color: l.color }));
        return missing(known).concat(known);
      }
      return [
        { value: 'issue', label: 'Issue' },
        { value: 'pull', label: 'Pull request' },
        { value: 'note', label: 'Note' },
      ];
    },

    isOn(key, value) {
      return key === 'kind' ? this.kind === value : this[key].includes(value);
    },

    toggle(key, value) {
      if (key === 'kind') {
        this.kind = value;
        this.menu = '';
      } else {
        this[key] = this[key].includes(value) ? this[key].filter((v) => v !== value) : this[key].concat(value);
      }
      this.sync();
    },

    remove(chip) {
      if (chip.key === 'kind') this.kind = '';
      else this[chip.key] = this[chip.key].filter((v) => v !== chip.value);
      this.sync();
    },

    clear() {
      this.text = this.draft = this.kind = '';
      this.assignee = [];
      this.label = [];
      this.sync();
    },

    // The search field takes qualifiers; what it sets joins the menus' choices, and the rest is the text.
    submitSearch() {
      const q = this.parse(this.draft);
      this.assignee = [...new Set(this.assignee.concat(q.assignee))];
      this.label = [...new Set(this.label.concat(q.label))];
      this.kind = q.kind || this.kind;
      this.text = q.text;
      this.draft = q.text;
      this.sync();
    },

    parse(raw) {
      const q = { text: '', assignee: [], label: [], kind: '' };
      const rest = [];
      (raw.match(/(?:[^\s"]+|"[^"]*")+/g) || []).forEach((tok) => {
        const m = tok.match(/^(\w+):(.+)$/);
        const k = m && m[1].toLowerCase();
        const v = m && m[2].replace(/^"|"$/g, '');
        if (k === 'assignee') q.assignee.push(v);
        else if (k === 'no' && v.toLowerCase() === 'assignee') q.assignee.push('-');
        else if (k === 'label') q.label.push(v);
        else if (k === 'type' && ['issue', 'pull', 'note'].includes(v.toLowerCase())) q.kind = v.toLowerCase();
        else rest.push(tok.replace(/"/g, ''));
      });
      q.text = rest.join(' ');
      return q;
    },

    readHash() {
      const m = location.hash.match(/^#q=(.*)$/);
      const q = this.parse(m ? decodeURIComponent(m[1].replace(/\+/g, ' ')) : '');
      this.assignee = q.assignee;
      this.label = q.label;
      this.kind = q.kind;
      this.text = this.draft = q.text;
    },

    queryString() {
      const quote = (v) => (/\s/.test(v) ? '"' + v + '"' : v);
      const parts = [];
      this.assignee.forEach((a) => parts.push(a === '-' ? 'no:assignee' : 'assignee:' + quote(a)));
      this.label.forEach((l) => parts.push('label:' + quote(l)));
      if (this.kind) parts.push('type:' + this.kind);
      if (this.text) parts.push(this.text);
      return parts.join(' ');
    },

    sync() {
      const q = this.queryString();
      history.replaceState(null, '', location.pathname + location.search + (q ? '#q=' + encodeURIComponent(q) : ''));
      this.apply();
    },

    matches(f) {
      if (this.kind && f.k !== this.kind) return false;
      if (this.assignee.length && !this.assignee.some((a) => (a === '-' ? !f.a.length : f.a.includes(a)))) return false;
      if (this.label.length && !this.label.some((l) => f.l.includes(l))) return false;
      return !this.text || f.t.toLowerCase().includes(this.text.toLowerCase());
    },

    apply() {
      const on = this.filtering;
      this.board.toggleAttribute('data-filtering', on);
      let total = 0;
      let shown = 0;
      this.board.querySelectorAll('[data-drop="kanban-column"]').forEach((col) => {
        const cards = Array.from(col.querySelectorAll('[data-drag="kanban-card"]'));
        let visible = 0;
        cards.forEach((card) => {
          let f = { t: '', a: [], l: [], k: '' };
          try {
            f = JSON.parse(card.dataset.filter);
          } catch (_) {}
          const show = !on || this.matches(f);
          card.hidden = !show;
          if (show) visible++;
        });
        total += cards.length;
        shown += visible;
        const count = col.querySelector('[data-column-count]');
        const text = on ? visible + ' of ' + cards.length : String(cards.length);
        if (count) count.textContent = text;
        const stageCount = this.board.querySelector(`[data-stage-count="${col.dataset.columnId}"]`);
        if (stageCount) stageCount.textContent = text;
        const stage = this.board.querySelector(`[data-stage="${col.dataset.columnId}"]`);
        if (stage) stage.toggleAttribute('data-stage-none', on && visible === 0);
        const empty = col.querySelector('[data-filter-empty]');
        if (empty) empty.hidden = !(on && cards.length > 0 && visible === 0);
      });
      this.total = total;
      this.shown = shown;
      // A phone shows one stage: when the filter leaves it empty, open the first stage that has a match. On load this
      // runs before Alpine has bound the stage buttons (the filter bar comes first) or restored the saved stage, so it
      // waits a task.
      if (on && shown > 0) {
        setTimeout(() => {
          const current = this.board.querySelector('[data-stage][aria-pressed="true"]');
          if (!current || !current.hasAttribute('data-stage-none')) return;
          const first = this.board.querySelector('[data-stage]:not([data-stage-none])');
          // Not a click on it: an open filter menu would take that for one outside itself, and close.
          if (first) this.pickStage(first.dataset.stage);
        });
      }
      this.announce = on ? shown + ' of ' + total + ' cards match' : '';
    },
  }));

  Alpine.data('columnDialog', () => ({
    name: '',
    error: '',
    busy: false,

    get blank() {
      return this.name.trim() === '';
    },

    init() {
      this.$el.closest('dialog').addEventListener('close', () => {
        this.name = '';
        this.error = '';
        this.busy = false;
      });
    },

    async submit() {
      if (this.busy || this.blank) return;
      this.busy = true;
      this.error = '';
      try {
        await send('POST', projectURL(this.$el, '/columns'), { name: this.name.trim() });
        window.location.reload();
      } catch (err) {
        this.error = err.message;
        this.busy = false;
      }
    },
  }));

  // columnMenu is a column header's ⋯ popover. Delete column swaps the menu for an inline
  // confirmation in the same popover; a failed delete keeps it open with the error.
  Alpine.data('columnMenu', () => ({
    open: false,
    confirming: false,
    busy: false,
    error: '',

    toggle() {
      if (this.open) this.close();
      else this.open = true;
    },

    // A click outside mid-request must not hide the pending delete or its error.
    close() {
      if (this.busy) return;
      this.open = false;
      this.confirming = false;
      this.error = '';
    },

    ask() {
      this.error = '';
      this.confirming = true;
      this.$nextTick(() => focusWhenShown(this.$refs.confirmDelete));
    },

    cancel() {
      if (this.busy) return;
      this.confirming = false;
      this.error = '';
      this.$nextTick(() => focusWhenShown(this.$refs.deleteItem));
    },

    onEscape(e) {
      if (this.busy) {
        e.preventDefault();
        return;
      }
      if (this.confirming) {
        e.preventDefault();
        this.cancel();
      } else if (this.open) {
        e.preventDefault();
        this.close();
        this.$refs.trigger.focus();
      }
    },

    async remove() {
      if (this.busy) return;
      this.busy = true;
      this.error = '';
      try {
        await send('DELETE', projectURL(this.$root, `/columns/${this.$root.dataset.columnId}`));
        window.location.reload();
      } catch (err) {
        this.error = err.message;
        this.busy = false;
      }
    },
  }));

  // linkPicker searches the repo's issues and PRs by title fragment or #number and
  // dispatches card-link-picked with the pick.
  Alpine.data('linkPicker', () => ({
    text: '',
    results: [],
    active: 0,
    pending: false,
    searched: false,
    error: '',
    listStyle: '',
    seq: 0,
    unbind: null,

    get query() {
      const q = this.text.trim().replace(/^#/, '');
      return q ? q : null;
    },

    get showList() {
      return this.query !== null && (this.pending || this.searched || this.results.length > 0);
    },

    init() {
      const follow = () => {
        if (this.showList) this.place();
      };
      const onClose = () => this.reset();
      const dialog = this.$el.closest('dialog');
      window.addEventListener('scroll', follow, true);
      window.addEventListener('resize', follow);
      if (dialog) dialog.addEventListener('close', onClose);
      this.unbind = () => {
        window.removeEventListener('scroll', follow, true);
        window.removeEventListener('resize', follow);
        if (dialog) dialog.removeEventListener('close', onClose);
      };
    },

    destroy() {
      if (this.unbind) this.unbind();
    },

    onFocusOut(e) {
      if (!this.$el.contains(e.relatedTarget)) this.reset();
    },

    // The list opens below the input unless that leaves too little room and more fits above;
    // it scrolls within the room it has, so it is never cut off by the viewport.
    place() {
      const r = this.$refs.input.getBoundingClientRect();
      const below = window.innerHeight - r.bottom - LIST_EDGE;
      const above = r.top - LIST_EDGE;
      const down = below >= LIST_MIN_ROOM || below >= above;
      const height = Math.min(LIST_MAX_HEIGHT, down ? below : above);
      // Anchoring to the input's top edge keeps a short list next to the input when it opens above.
      const anchor = down ? `top:${r.bottom + 4}px` : `bottom:${window.innerHeight - r.top + 4}px`;
      this.listStyle = `position:fixed;left:${r.left}px;${anchor};width:${r.width}px;max-height:${height}px`;
    },

    reset() {
      this.seq++;
      this.text = '';
      this.results = [];
      this.pending = false;
      this.searched = false;
      this.error = '';
    },

    async search() {
      const q = this.query;
      const seq = ++this.seq;
      if (q === null) {
        this.results = [];
        this.pending = false;
        this.searched = false;
        this.error = '';
        return;
      }
      this.pending = true;
      this.place();
      try {
        const r = await send('GET', projectURL(this.$el, '/card-targets?q=' + encodeURIComponent(q)));
        const found = await r.json();
        if (seq !== this.seq) return;
        this.results = found || [];
        this.error = '';
      } catch (err) {
        if (seq !== this.seq) return;
        this.results = [];
        this.error = 'Search failed: ' + err.message;
      }
      this.active = 0;
      this.pending = false;
      this.searched = true;
      this.place();
    },

    move(step) {
      if (!this.results.length) return;
      this.active = (this.active + step + this.results.length) % this.results.length;
    },

    // Enter never submits the dialog while a search is pending or empty.
    enterPick() {
      if (!this.pending && this.results.length) this.pick(this.results[this.active]);
    },

    pick(target) {
      this.$dispatch('card-link-picked', {
        kind: target.kind,
        id: target.id,
        number: target.number,
        title: target.title,
        state: target.state,
      });
      this.reset();
    },
  }));
});
