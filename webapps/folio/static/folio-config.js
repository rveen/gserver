// Folio's options, loaded before its scripts by every page (the header in
// .conf/context.ogdl) and by the print view (the print template in
// .conf/config.ogdl), so that a formula is the same on the screen and on paper.
//
// FolioTeX is read by both TeX front ends: folio-math-tex.js on the screen,
// folio-tex.js before paginating. The defaults: \( … \) inline, \[ … \]
// display, the AMS environments numbered, \label, \eqref and \ref. Not $:
// in a template $ is OGDL's, and a Markdown page's $…$ and $$…$$ reach the
// browser as \( … \) and \[ … \] (golib's document package).
window.FolioTeX = {};

// The screen: check that the math font has a MATH table (static/style.css
// loads it), as the print view does with PagedConfig.settings.mathFont.
window.FolioMath = { mathFont: "Noto Sans Math" };
