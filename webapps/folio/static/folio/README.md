# Folio

The paged-media engine this site prints with, as built by `pnpm build` from
[trukeio/folio](https://github.com/trukeio/folio) at commit
`a73682f5ed09493b91ee93cbb2869c16cbe9523d` (the commit nomo pins too; the
polyfill matches nomo's hashes of that build). Folio is MIT (`LICENSE`); the
TeX files bundle Temml (MIT), see `THIRD-PARTY-LICENSES.md`.

| File | Loaded by | Does |
| --- | --- | --- |
| `folio-math-tex.min.js` | every page (`header` in `.conf/context.ogdl`) | TeX to MathML, then the equations numbered, broken and referred to on the screen, with no pages |
| `folio-tex.min.js` | the `print` template (`.conf/config.ogdl`) | TeX to MathML before the page is paginated |
| `folio.polyfill.min.js` | the `print` template | Paginates the page into the sheets that are printed |

Both TeX files read `window.FolioTeX`, so a page gives the same formulas on
the screen and on paper. To update, build another commit of Folio and copy
these files, its `LICENSE` and its `THIRD-PARTY-LICENSES.md` from `dist/`.
