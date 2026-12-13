import { EditorState, Compartment } from '@codemirror/state';
import { EditorView, keymap, lineNumbers, highlightActiveLine, highlightActiveLineGutter, drawSelection } from '@codemirror/view';
import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands';
import { syntaxHighlighting, indentOnInput, bracketMatching, StreamLanguage } from '@codemirror/language';
import { classHighlighter } from '@lezer/highlight';
import { javascript } from '@codemirror/lang-javascript';
import { python } from '@codemirror/lang-python';
import { go } from '@codemirror/lang-go';
import { html } from '@codemirror/lang-html';
import { css } from '@codemirror/lang-css';
import { json } from '@codemirror/lang-json';
import { markdown } from '@codemirror/lang-markdown';
import { yaml } from '@codemirror/lang-yaml';
import { sql } from '@codemirror/lang-sql';
import { rust } from '@codemirror/lang-rust';
import { java } from '@codemirror/lang-java';
import { cpp } from '@codemirror/lang-cpp';
import { php } from '@codemirror/lang-php';
import { xml } from '@codemirror/lang-xml';

const languages = {
  js: () => javascript(), mjs: () => javascript(), cjs: () => javascript(), jsx: () => javascript({ jsx: true }),
  ts: () => javascript({ typescript: true }), tsx: () => javascript({ typescript: true, jsx: true }),
  py: () => python(), go: () => go(), html: () => html(), htm: () => html(), templ: () => html(),
  css: () => css(), json: () => json(), md: () => markdown(), markdown: () => markdown(),
  yml: () => yaml(), yaml: () => yaml(), sql: () => sql(), rs: () => rust(), java: () => java(),
  c: () => cpp(), h: () => cpp(), cc: () => cpp(), cpp: () => cpp(), hpp: () => cpp(),
  php: () => php(), xml: () => xml(), svg: () => xml(),
};

const languageFor = (filename) => {
  const ext = (filename.split('/').pop().split('.').pop() || '').toLowerCase();
  const make = filename.includes('.') ? languages[ext] : undefined;
  return make ? make() : [];
};

// Colours come from the app's tokens so the editor follows light and dark; the syntax
// palette is local because the app's code themes style server-rendered .hl-* spans only.
const css_ = `
.cz-editor{--cz-kw:#cf222e;--cz-str:#0a3069;--cz-num:#0550ae;--cz-fn:#6639ba;--cz-com:#57606a;--cz-type:#953800}
.dark .cz-editor{--cz-kw:#ff7b72;--cz-str:#a5d6ff;--cz-num:#79c0ff;--cz-fn:#d2a8ff;--cz-com:#8b949e;--cz-type:#ffa657}
.cz-editor .tok-keyword,.cz-editor .tok-operatorKeyword,.cz-editor .tok-modifier{color:var(--cz-kw)}
.cz-editor .tok-string,.cz-editor .tok-string2,.cz-editor .tok-regexp{color:var(--cz-str)}
.cz-editor .tok-number,.cz-editor .tok-bool,.cz-editor .tok-atom,.cz-editor .tok-literal{color:var(--cz-num)}
.cz-editor .tok-variableName.tok-definition,.cz-editor .tok-propertyName.tok-definition,.cz-editor .tok-function{color:var(--cz-fn)}
.cz-editor .tok-typeName,.cz-editor .tok-className,.cz-editor .tok-tagName,.cz-editor .tok-namespace{color:var(--cz-type)}
.cz-editor .tok-comment{color:var(--cz-com);font-style:italic}
.cz-editor .tok-heading{font-weight:600}.cz-editor .tok-emphasis{font-style:italic}.cz-editor .tok-strong{font-weight:600}
.cz-editor .tok-link,.cz-editor .tok-url{text-decoration:underline}
`;

const theme = EditorView.theme({
  '&': { color: 'hsl(var(--foreground))', backgroundColor: 'hsl(var(--field))', border: '1px solid hsl(var(--input))', borderRadius: 'calc(var(--radius) - 2px)', fontSize: '13px', maxHeight: '70vh' },
  '&.cm-focused': { outline: '2px solid hsl(var(--ring))', outlineOffset: '0' },
  '.cm-scroller': { fontFamily: 'var(--font-mono, ui-monospace, monospace)', lineHeight: '1.5', minHeight: '24rem' },
  '.cm-content': { caretColor: 'hsl(var(--foreground))', padding: '8px 0' },
  '.cm-cursor': { borderLeftColor: 'hsl(var(--foreground))' },
  '.cm-gutters': { backgroundColor: 'hsl(var(--muted))', color: 'hsl(var(--muted-foreground))', borderRight: '1px solid hsl(var(--border))' },
  '.cm-activeLine': { backgroundColor: 'hsl(var(--accent) / 0.5)' },
  '.cm-activeLineGutter': { backgroundColor: 'hsl(var(--accent))', color: 'hsl(var(--foreground))' },
  '&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground, .cm-selectionBackground, .cm-content ::selection': { backgroundColor: 'hsl(var(--ring) / 0.3)' },
  '.cm-matchingBracket': { backgroundColor: 'hsl(var(--ring) / 0.25)', outline: 'none' },
});

let styled = false;
const injectStyle = () => {
  if (styled) return;
  styled = true;
  const el = document.createElement('style');
  el.textContent = css_;
  document.head.appendChild(el);
};

// Returns { view, setFilename }, or null if the textarea is already mounted. setFilename
// re-picks the language and accessible name when the path input changes.
const mount = (textarea, { filename = '' } = {}) => {
  if (textarea.dataset.czEditor) return null;
  textarea.dataset.czEditor = '1';
  injectStyle();
  const lang = new Compartment();
  const label = new Compartment();
  const labelFor = (name) => EditorView.contentAttributes.of({ 'aria-label': name || 'File contents', spellcheck: 'false' });
  const host = document.createElement('div');
  host.className = 'cz-editor';
  textarea.after(host);
  const view = new EditorView({
    parent: host,
    state: EditorState.create({
      // The server leads the value with a newline to survive the HTML parser.
      doc: textarea.value.replace(/^\n/, ''),
      extensions: [
        lineNumbers(), highlightActiveLineGutter(), highlightActiveLine(), drawSelection(),
        history(), indentOnInput(), bracketMatching(),
        syntaxHighlighting(classHighlighter),
        keymap.of([...defaultKeymap, ...historyKeymap, indentWithTab]),
        lang.of(languageFor(filename)),
        theme,
        label.of(labelFor(filename)),
        EditorView.updateListener.of((u) => {
          if (u.docChanged) textarea.value = u.state.doc.toString();
        }),
      ],
    }),
  });
  textarea.value = view.state.doc.toString();
  textarea.hidden = true;
  textarea.style.display = 'none';
  // Labels point at the textarea; send a click on one to the editor.
  if (textarea.id) {
    document.querySelectorAll('label[for="' + textarea.id + '"]').forEach((l) => {
      l.addEventListener('click', () => view.focus());
    });
  }
  const setFilename = (name) =>
    view.dispatch({ effects: [lang.reconfigure(languageFor(name)), label.reconfigure(labelFor(name))] });
  return { view, setFilename };
};

window.CzEditor = { mount, languageFor };
