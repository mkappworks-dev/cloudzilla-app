// Prepares wrapped diff lines (the "Diff lines that wrap" rules in tailwind/input.css). CSS alone breaks after a "-"
// sign or a line's indentation, which strands the sign on a row of its own, and splits a long token anywhere. Each cell
// gets a joiner after its sign and indentation, and <wbr>s at the punctuation inside runs too long to fit. Both add
// nothing to copied text. Run again through window.czDiffWrap when a cell starts to wrap.
(function () {
  var LONG_RUN = 16;
  var phone = matchMedia('(width < 40rem)');

  function insertAt(cell, positions) {
    var walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
    var nodes = [];
    for (var at = 0, n = walker.nextNode(); n; at += n.length, n = walker.nextNode()) nodes.push([n, at]);
    // From the end, so a split leaves the earlier offsets true. A position between two nodes goes in the first, beside the
    // indentation keepIndent wraps.
    for (var i = nodes.length - 1; i >= 0; i--) {
      while (positions.length && positions[positions.length - 1].at > nodes[i][1]) {
        var p = positions.pop();
        var rest = nodes[i][0].splitText(p.at - nodes[i][1]);
        rest.before(p.el);
      }
    }
  }

  function prepare(cell) {
    cell.dataset.wrapReady = '';
    var text = cell.textContent;
    var sign = cell.classList.contains('diff-code') ? 1 : 0;
    var start = sign + text.slice(sign).search(/\S/);
    if (start < sign) return;
    var positions = [];
    if (start > 0) {
      var join = document.createElement('span');
      join.className = 'diff-join';
      positions.push({ at: start, el: join });
    }
    var run = /\S+/g;
    run.lastIndex = start;
    for (var m; (m = run.exec(text)); ) {
      if (m[0].length < LONG_RUN) continue;
      for (var i = 1; i < m[0].length; i++) {
        if (/[([{,;:./=|+>-]/.test(m[0][i - 1]) && /[\w"'`]/.test(m[0][i])) {
          positions.push({ at: m.index + i, el: document.createElement('wbr') });
        }
      }
    }
    insertAt(cell, positions);
    if (start > sign) keepIndent(join);
  }

  // A joiner holds a sign, but Chrome still breaks after a tab or space before it unless that sits in white-space: pre.
  function keepIndent(join) {
    var space = join.previousSibling;
    if (!space || space.nodeType !== Node.TEXT_NODE) return;
    var from = space.data.search(/\s+$/);
    var indent = from > 0 ? space.splitText(from) : space;
    var keep = document.createElement('span');
    keep.className = 'diff-indent';
    indent.replaceWith(keep);
    keep.append(indent);
  }

  function run() {
    var cells = '.wrap-lines .diff-code:not([data-wrap-ready])';
    if (phone.matches) cells += ', .diff-text:not([data-wrap-ready])';
    document.querySelectorAll(cells).forEach(prepare);
  }
  window.czDiffWrap = run;
  document.addEventListener('htmx:after:swap', run);
  phone.addEventListener('change', run);
  run();
})();
