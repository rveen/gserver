# TODO

## `R.urlbase` is one level too short for `?m=raw` on a directory without an index

`fn.FNode.GetRaw` always sets `Type = "file"`, even when the path is a
directory with no `index.*`/`readme.*`. `urlBase()` (`request.go`) therefore
treats the last path segment as a file name and drops it:

```
GET /sub/?m=raw   ->  R.urlbase = "/"   (should be "/sub/")
```

This was already the case before `urlBase()` was introduced. Possible fixes:
leave `Type` as `"dir"` in `GetRaw` when the node is a directory (golib), or
have `urlBase()` treat a URL ending in `/` as a directory whatever the type.
