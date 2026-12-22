// The listener sits on the document so rows added later are covered.
(() => {
  const markdown = (name) => /\.(md|markdown|mdx)$/i.test(name.trim());
  document.addEventListener('input', (event) => {
    const input = event.target;
    if (!(input instanceof HTMLInputElement) || !input.hasAttribute('data-file-kind')) return;
    const editor = input.closest('section')?.querySelector('[data-md-editor]');
    if (!editor) return;
    editor.toggleAttribute('data-md-plain', !markdown(input.value));
    const pane = editor.querySelector('[data-md-pane="preview"]');
    if (pane && !pane.classList.contains('hidden')) editor.querySelector('[data-md-tab="write"]')?.click();
  });
})();
