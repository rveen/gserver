// TeX in the page, MathML out. Temml (static/temml/) converts each formula
// in the browser once the page has loaded, the way Folio's TeX front end
// uses it (Folio, doc/tex.md), without Folio:
//
//   \( … \)                          inline
//   \[ … \]                          display, not numbered
//   \begin{equation} … \end{equation}  display, numbered; also align, gather,
//                                    multline, alignat and flalign. A starred
//                                    one is not numbered, nor is \notag.
//   \label{key}  \eqref{key}  \ref{key}  \tag{7a}  \tag*{A}
//
// Not $ … $: in a page or template of this server $ is OGDL's. Markdown
// pages are not templates: there formulas are written $ … $ and $$ … $$,
// and golib's document package sends them to the page as \( … \) and
// \[ … \]. Write a literal "<" in a formula in HTML as \lt or &lt;,
// because the browser reads the page before Temml does. Nothing in script,
// style, textarea, pre, code, math, svg or an element of class tex-ignore
// is converted.
//
// As in Folio, Temml numbers nothing. Its numbering is a 100%-wide table
// with a column for the number, which Firefox lays out at the formula's own
// width. So the numbered environments are unwrapped into their unnumbered
// forms (align into aligned, …), \label, \tag and \notag are taken out
// first, and the number is put beside the formula here: one number per
// display, counted down the page. \eqref and \ref become links, in the text
// or inside a formula, and say the number.
//
// Definitions hold for the whole page: \newcommand, \renewcommand, \def and
// \DeclareMathOperator in one formula are in force in the next. A formula
// that only defines shows nothing.
(function () {
  'use strict';

  var MATHML = 'http://www.w3.org/1998/Math/MathML';
  var IGNORE = 'script, noscript, style, textarea, pre, code, math, svg, .tex-ignore';
  // The display environments, and the unnumbered form each becomes.
  // Temml has no multlined, so multline becomes multline*.
  var UNWRAP = {
    equation: '', align: 'aligned', flalign: 'aligned', alignat: 'alignedat',
    gather: 'gathered', multline: 'multline*'
  };
  var ENVIRONMENT = /^\s*\\begin\s*\{([a-zA-Z]+)(\*?)\}([\s\S]*)\\end\s*\{\1\2\}\s*$/;
  // A reference inside a formula is handed to Temml as \ref{texref<i>}.
  var PLACEHOLDER = 'texref';

  // First in the head, so that a rule of the site's own comes later and wins.
  // The second rule outweighs Temml's math.tml-display { width: 100% }.
  var CSS =
    '.tex-eq { display: grid; grid-template-columns: 1fr auto 1fr; align-items: center; margin: 1em 0; }\n' +
    '.tex-eq > math.tml-display { grid-column: 2; width: auto; margin: 0; }\n' +
    '.tex-eqno { grid-column: 3; justify-self: end; padding-left: 1em; }\n' +
    'a.tex-ref, a.tex-eqref { white-space: nowrap; }\n';

  var macros = {};       // shared by every formula: \gdef persists in it
  var labels = {};       // key → text of its number, "1" or the tag
  var refs = [];         // every reference link, filled in at the end
  var count = 0;
  var problems = { errors: [], unclosed: [], duplicateLabels: [], dropped: [], unresolved: [] };

  // ---- Strings

  // The control sequence at i (a backslash): its name, without the backslash.
  function controlWord(tex, i) {
    var m = /^[a-zA-Z]+/.exec(tex.slice(i + 1, i + 64));
    return m ? m[0] : (tex[i + 1] || '');
  }

  // A {…} group starting at i, after spaces: its content and where it ends.
  function group(tex, i) {
    var at = i;
    while (tex[at] === ' ' || tex[at] === '\n' || tex[at] === '\t') at++;
    if (tex[at] !== '{') return null;
    var depth = 0;
    for (var j = at; j < tex.length; j++) {
      var c = tex[j];
      if (c === '\\') j++;
      else if (c === '{') depth++;
      else if (c === '}' && --depth === 0) return { content: tex.slice(at + 1, j), to: j + 1 };
    }
    return null;
  }

  // ---- Finding the TeX in a text node

  // Where `close` (\) or \]) starts, from i on, or -1.
  function findClose(s, i, close) {
    for (var j = i; j < s.length; j++) {
      if (s[j] !== '\\') continue;
      if (s.substr(j, 2) === close) return j;
      j++;
    }
    return -1;
  }

  // Just past the \end{name} that closes the environment whose body starts at i.
  function findEnd(s, i, name) {
    var depth = 1;
    for (var j = i; j < s.length; j++) {
      if (s[j] !== '\\') continue;
      var word = controlWord(s, j);
      if (word === 'begin' || word === 'end') {
        var g = group(s, j + 1 + word.length);
        if (g !== null && g.content === name) {
          depth += word === 'begin' ? 1 : -1;
          if (depth === 0) return g.to;
          j = g.to - 1;
          continue;
        }
      }
      j += word.length;
    }
    return -1;
  }

  // The text split into strings and found items: {tex, display} or {key, eq}.
  // \\( is an escaped backslash and a parenthesis, not a formula.
  function scan(s) {
    var out = [];
    var text = '';
    var i = 0;
    function found(item, to) {
      if (text !== '') out.push(text);
      text = '';
      out.push(item);
      i = to;
    }
    while (i < s.length) {
      if (s[i] !== '\\') { text += s[i++]; continue; }
      var next = s[i + 1];
      if (next === '(' || next === '[') {
        var close = findClose(s, i + 2, next === '(' ? '\\)' : '\\]');
        if (close >= 0) { found({ tex: s.slice(i + 2, close), display: next === '[' }, close + 2); continue; }
        problems.unclosed.push(s.slice(i, i + 60));
        text += s.slice(i, i + 2);
        i += 2;
        continue;
      }
      var word = controlWord(s, i);
      var after = i + 1 + word.length;
      if (word === 'begin') {
        var g = group(s, after);
        if (g !== null && UNWRAP.hasOwnProperty(g.content.replace(/\*$/, ''))) {
          var end = findEnd(s, g.to, g.content);
          if (end >= 0) { found({ tex: s.slice(i, end), display: true }, end); continue; }
          problems.unclosed.push(s.slice(i, i + 60));
        }
      } else if (word === 'ref' || word === 'eqref') {
        var arg = group(s, after);
        if (arg !== null) { found({ key: arg.content.trim(), eq: word === 'eqref' }, arg.to); continue; }
      }
      text += s.slice(i, after);
      i = after;
    }
    if (text !== '') out.push(text);
    return out;
  }

  // ---- What Temml is given

  // Split at the \\ that ends a row of this formula: not one inside braces,
  // nor one inside a nested environment such as cases.
  function splitRows(tex) {
    var rows = [];
    var depth = 0;
    var from = 0;
    for (var i = 0; i < tex.length; i++) {
      var c = tex[i];
      if (c === '{') depth++;
      else if (c === '}') depth--;
      else if (c === '\\') {
        var word = controlWord(tex, i);
        if (word === 'begin') depth++;
        else if (word === 'end') depth--;
        else if (word === '\\' && depth === 0) {
          rows.push(tex.slice(from, i));
          from = i + 2;
        }
        i += word.length;
      }
    }
    rows.push(tex.slice(from));
    return rows;
  }

  // Take \label, \tag, \notag and \nonumber out of one row, and put
  // placeholders for references.
  function extract(row, out) {
    var text = '';
    var notag = false;
    var i = 0;
    while (i < row.length) {
      if (row[i] !== '\\') { text += row[i++]; continue; }
      var word = controlWord(row, i);
      var after = i + 1 + word.length;
      if (word === 'notag' || word === 'nonumber') {
        notag = true;
        i = after;
        continue;
      }
      if (word === 'label' || word === 'ref' || word === 'eqref') {
        var arg = group(row, after);
        if (arg !== null) {
          var key = arg.content.trim();
          if (word !== 'label') {
            text += '\\ref{' + PLACEHOLDER + out.refs.length + '}';
            out.refs.push({ key: key, eq: word === 'eqref' });
          } else if (out.label === null) {
            out.label = key;
          } else {
            out.dropped.push('\\label{' + key + '}');
          }
          i = arg.to;
          continue;
        }
      }
      if (word === 'tag') {
        var bare = row[after] === '*';
        var tag = group(row, bare ? after + 1 : after);
        if (tag !== null) {
          if (out.tag === null) out.tag = { text: tag.content.trim(), bare: bare };
          else out.dropped.push('\\tag{' + tag.content.trim() + '}');
          i = tag.to;
          continue;
        }
      }
      text += row.slice(i, after);
      i = after;
    }
    return { text: text, notag: notag };
  }

  // The name being defined: {\foo} or \foo.
  function definedName(tex, i) {
    var braced = group(tex, i);
    if (braced !== null) {
      var name = braced.content.trim();
      return /^\\([a-zA-Z]+|.)$/.test(name) ? { name: name, to: braced.to } : null;
    }
    var m = /^\s*(\\(?:[a-zA-Z]+|.))/.exec(tex.slice(i, i + 64));
    return m === null ? null : { name: m[1], to: i + m[0].length };
  }

  // Temml keeps a definition from one formula to the next only when it is a
  // \gdef, so \newcommand{\pd}[2]{…} becomes \gdef\pd#1#2{…}, \def becomes
  // \gdef, and \DeclareMathOperator a \gdef of an \operatorname. A command
  // with an optional argument has no \gdef form and is left as written.
  function globalDefinitions(tex) {
    var out = '';
    var i = 0;
    while (i < tex.length) {
      if (tex[i] !== '\\') { out += tex[i++]; continue; }
      var word = controlWord(tex, i);
      var after = i + 1 + word.length;
      var star = tex[after] === '*';
      var name, body = null;
      if (word === 'def') {
        out += '\\gdef';
        i = after;
        continue;
      }
      if (word === 'newcommand' || word === 'renewcommand' || word === 'providecommand') {
        name = definedName(tex, star ? after + 1 : after);
        if (name !== null) {
          var at = name.to;
          var params = '';
          var n = /^\s*\[(\d)\]/.exec(tex.slice(at, at + 16));
          if (n !== null) {
            for (var k = 1; k <= Number(n[1]); k++) params += '#' + k;
            at += n[0].length;
          }
          if (!/^\s*\[/.test(tex.slice(at, at + 16))) body = group(tex, at);
          if (body !== null) {
            out += '\\gdef' + name.name + params + '{' + body.content + '}';
            i = body.to;
            continue;
          }
        }
      } else if (word === 'DeclareMathOperator') {
        name = definedName(tex, star ? after + 1 : after);
        if (name !== null) body = group(tex, name.to);
        if (body !== null) {
          out += '\\gdef' + name.name + '{\\operatorname' + (star ? '*' : '') + '{' + body.content + '}}';
          i = body.to;
          continue;
        }
      }
      out += tex.slice(i, after);
      i = after;
    }
    return out;
  }

  // The formula as Temml should see it, and how it is numbered.
  function prepare(source, display) {
    var out = { tex: source, numbered: false, label: null, tag: null, refs: [], dropped: [] };
    var body = source;
    var env = null;
    var m = ENVIRONMENT.exec(source);
    if (m !== null && UNWRAP.hasOwnProperty(m[1])) {
      env = { name: m[1], starred: m[2] === '*' };
      body = m[3];
    }
    // AMS numbers a row unless it says \notag; one number per display means
    // numbered if any row is.
    var anyRowNumbered = false;
    body = splitRows(body).map(function (row) {
      var r = extract(row, out);
      if (!r.notag) anyRowNumbered = true;
      return r.text;
    }).join('\\\\');

    var tex = body;
    if (env !== null && UNWRAP[env.name] !== '') {
      var inner = UNWRAP[env.name];
      if (env.name === 'alignat') {
        // \begin{alignat}{2}: the column count is the body's first group.
        var cols = /^\s*\{[^{}]*\}/.exec(body);
        var n = cols ? cols[0] : '{1}';
        tex = '\\begin{' + inner + '}' + n + body.slice(cols ? n.length : 0) + '\\end{' + inner + '}';
      } else {
        tex = '\\begin{' + inner + '}' + body + '\\end{' + inner + '}';
      }
    }
    out.tex = globalDefinitions(tex);

    if (!display) {
      // An inline formula is never numbered. A tag there has nowhere to go.
      if (out.tag !== null) out.dropped.push('\\tag{' + out.tag.text + '}');
      out.tag = null;
    } else {
      out.numbered = out.tag !== null || (env !== null && !env.starred && anyRowNumbered);
    }
    return out;
  }

  // ---- To MathML

  function anchor(key, eq) {
    var a = document.createElement('a');
    a.className = eq ? 'tex-eqref' : 'tex-ref';
    a.setAttribute('href', '#' + key);
    refs.push(a);
    return a;
  }

  // A formula that does not parse shows its source, and the page goes on.
  function errorMath(source, display) {
    var math = document.createElementNS(MATHML, 'math');
    if (display) math.setAttribute('display', 'block');
    var merror = document.createElementNS(MATHML, 'merror');
    var mtext = document.createElementNS(MATHML, 'mtext');
    mtext.textContent = source;
    merror.appendChild(mtext);
    math.appendChild(merror);
    return math;
  }

  // A formula that only defined macros has nothing to show.
  function isEmpty(math) {
    var all = math.querySelectorAll('*');
    for (var i = 0; i < all.length; i++) {
      if (['semantics', 'annotation', 'annotation-xml'].indexOf(all[i].localName) < 0) return false;
    }
    return true;
  }

  // One formula to a node for the page, or null when there is nothing to show.
  function convert(source, display) {
    var p = prepare(source, display);
    problems.dropped.push.apply(problems.dropped, p.dropped);
    var html;
    try {
      html = temml.renderToString(p.tex, { displayMode: display, annotate: true, macros: macros, throwOnError: true });
    } catch (e) {
      problems.errors.push({ tex: source, message: e && e.message ? e.message : String(e) });
      return errorMath(source, display);
    }
    var template = document.createElement('template');
    template.innerHTML = html;
    var math = template.content.firstElementChild;
    if (math === null || isEmpty(math)) return null;

    // The annotation is the author's TeX, not what Temml was given.
    var annotation = math.querySelector('annotation');
    if (annotation !== null) annotation.textContent = source;
    // multline* comes back 100% wide.
    Array.prototype.forEach.call(math.querySelectorAll('mtable[style]'), function (t) {
      t.setAttribute('style', t.getAttribute('style').replace(/width:\s*100%;?/, ''));
    });
    // Temml's link is a MathML <a>, which MathML Core does not have: an HTML
    // link inside <mtext> instead.
    Array.prototype.forEach.call(math.querySelectorAll('[href^="#' + PLACEHOLDER + '"]'), function (el) {
      var ref = p.refs[Number(el.getAttribute('href').slice(PLACEHOLDER.length + 1))];
      if (ref === undefined) return;
      var mtext = document.createElementNS(MATHML, 'mtext');
      mtext.appendChild(anchor(ref.key, ref.eq));
      el.parentNode.replaceChild(mtext, el);
    });

    var label = p.label;
    if (label !== null && (labels.hasOwnProperty(label) || document.getElementById(label) !== null)) {
      problems.duplicateLabels.push(label);
      label = null;
    }
    if (!p.numbered) {
      if (label !== null) {
        math.id = label;
        labels[label] = null;   // a target with no number
      }
      return math;
    }
    var number = p.tag !== null ? p.tag.text : String(++count);
    var eq = document.createElement('span');
    eq.className = 'tex-eq';
    if (label !== null) {
      eq.id = label;
      labels[label] = number;
    }
    var no = document.createElement('span');
    no.className = 'tex-eqno';
    no.textContent = p.tag !== null && p.tag.bare ? number : '(' + number + ')';
    eq.appendChild(math);
    eq.appendChild(no);
    return eq;
  }

  // ---- The page

  function textNodes(root) {
    var walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
      acceptNode: function (n) {
        return n.parentElement.closest(IGNORE) === null && n.data.indexOf('\\') >= 0
          ? NodeFilter.FILTER_ACCEPT : NodeFilter.FILTER_REJECT;
      }
    });
    var list = [];
    while (walker.nextNode()) list.push(walker.currentNode);
    return list;
  }

  function render(root) {
    // In document order, because a definition in one formula is in force in
    // the next, and numbers count down the page.
    textNodes(root).forEach(function (node) {
      var pieces = scan(node.data);
      if (pieces.length === 1 && typeof pieces[0] === 'string') return;
      var frag = document.createDocumentFragment();
      pieces.forEach(function (p) {
        var out = typeof p === 'string' ? document.createTextNode(p)
          : p.key !== undefined ? anchor(p.key, p.eq)
          : convert(p.tex, p.display);
        if (out !== null) frag.appendChild(out);
      });
      node.parentNode.replaceChild(frag, node);
    });

    // References may point forward, so they are filled in last.
    refs.forEach(function (a) {
      var key = a.getAttribute('href').slice(1);
      var number = labels[key];
      if (!labels.hasOwnProperty(key)) problems.unresolved.push(key);
      var text = typeof number === 'string' ? number : '??';
      a.textContent = a.className === 'tex-eqref' ? '(' + text + ')' : text;
    });

    var kinds = [
      ['errors', 'formulas that did not parse'],
      ['unclosed', 'opening delimiters with no close'],
      ['duplicateLabels', 'labels used twice'],
      ['dropped', 'labels or tags beyond one per display, or a tag on inline math'],
      ['unresolved', 'references to no label']
    ];
    kinds.forEach(function (k) {
      if (problems[k[0]].length > 0) console.warn('TeX: ' + problems[k[0]].length + ' ' + k[1], problems[k[0]]);
    });
  }

  var style = document.createElement('style');
  style.id = 'tex-front-end';
  style.textContent = CSS;
  document.head.insertBefore(style, document.head.firstChild);
  render(document.body);
})();
