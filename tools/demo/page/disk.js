// A disk in memory, in the shape that Go's browser runtime expects, so that MCPstet reads and
// writes its settings and approvals without changes. Nothing on it is kept.
"use strict";
globalThis.memoryDisk = function (files, onWrite) {
  const fail = code => Object.assign(new Error(code), { code });
  let ids = 1;
  const folder = () => ({ id: ids++, names: new Map(), at: Date.now() });
  const root = folder();
  const parts = p => p.split("/").reduce((all, s) => (s === ".." ? all.slice(0, -1) : s && s !== "." ? [...all, s] : all), []);
  const find = p => parts(p).reduce((at, name) => at?.names?.get(name), root);
  // The folder that holds a path, and the last name of the path.
  const above = p => { const all = parts(p), name = all.pop(), into = all.reduce((at, s) => at?.names?.get(s), root); if (!into?.names) throw fail("ENOENT"); return [into, name]; };
  const makeFolders = p => parts(p).reduce((at, s) => { if (!at.names.has(s)) at.names.set(s, folder()); return at.names.get(s); }, root);
  for (const [p, bytes] of files) {
    makeFolders(p.slice(0, p.lastIndexOf("/")));
    const [into, name] = above(p);
    into.names.set(name, { id: ids++, bytes, at: Date.now() });
  }
  const info = e => {
    const dir = Boolean(e.names), size = dir ? 0 : e.bytes.length;
    return { dev: 1, ino: e.id, mode: dir ? 0o40700 : 0o100600, nlink: 1, uid: 0, gid: 0, rdev: 0, size, blksize: 4096, blocks: Math.ceil(size / 512), atimeMs: e.at, mtimeMs: e.at, ctimeMs: e.at, isDirectory: () => dir };
  };
  const open = new Map(), C = { O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128, O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536 };
  let next = 10;
  const need = p => { const e = find(p); if (!e) throw fail("ENOENT"); return e; };
  const handle = fd => { const h = open.get(fd); if (!h) throw fail("EBADF"); return h; };
  const resize = (e, n) => { const b = new Uint8Array(n); b.set(e.bytes.subarray(0, n)); e.bytes = b; e.at = Date.now(); };
  const calls = {
    open(p, flags) {
      let e = find(p);
      if (e && flags & C.O_CREAT && flags & C.O_EXCL) throw fail("EEXIST");
      if (e?.names && flags & 3) throw fail("EISDIR");
      if (e && !e.names && flags & C.O_DIRECTORY) throw fail("ENOTDIR");
      if (!e) {
        if (!(flags & C.O_CREAT)) throw fail("ENOENT");
        const [into, name] = above(p);
        into.names.set(name, (e = { id: ids++, bytes: new Uint8Array(0), at: Date.now() }));
      }
      if (flags & C.O_TRUNC && !e.names) resize(e, 0);
      open.set(next, { e, at: 0, append: Boolean(flags & C.O_APPEND) });
      return next++;
    },
    close(fd) { handle(fd); open.delete(fd); },
    read(fd, into, from, length, at) {
      const h = handle(fd);
      if (h.e.names) throw fail("EISDIR");
      const start = at ?? h.at, n = Math.max(0, Math.min(length, h.e.bytes.length - start));
      into.set(h.e.bytes.subarray(start, start + n), from);
      if (at === null || at === undefined) h.at += n;
      return n;
    },
    write(fd, data, from, length, at) {
      if (fd <= 2) { onWrite(fd, data.slice(from, from + length)); return length; }
      const h = handle(fd), start = h.append ? h.e.bytes.length : at ?? h.at;
      if (start + length > h.e.bytes.length) resize(h.e, start + length);
      h.e.bytes.set(data.subarray(from, from + length), start);
      if (at === null || at === undefined) h.at = start + length;
      return length;
    },
    fstat: fd => info(handle(fd).e),
    stat: p => info(need(p)),
    lstat: p => info(need(p)),
    readdir(p) { const e = need(p); if (!e.names) throw fail("ENOTDIR"); return [...e.names.keys()]; },
    mkdir(p) { const [into, name] = above(p); if (!name || into.names.has(name)) throw fail("EEXIST"); into.names.set(name, folder()); },
    unlink(p) { const [into, name] = above(p), e = need(p); if (e.names) throw fail("EISDIR"); into.names.delete(name); },
    rmdir(p) { const [into, name] = above(p), e = need(p); if (!e.names) throw fail("ENOTDIR"); if (e.names.size) throw fail("ENOTEMPTY"); into.names.delete(name); },
    rename(a, b) { const e = need(a), [from, was] = above(a), [to, name] = above(b); if (to.names.get(name)?.names) throw fail("EISDIR"); from.names.delete(was); to.names.set(name, e); },
    ftruncate(fd, n) { resize(handle(fd).e, n); },
    truncate(p, n) { resize(need(p), n); },
    readlink(p) { need(p); throw fail("EINVAL"); },
    fsync() {}, chmod() {}, fchmod() {}, chown() {}, fchown() {}, lchown() {}, utimes() {},
    link() { throw fail("ENOSYS"); }, symlink() { throw fail("ENOSYS"); },
  };
  const fs = { constants: C, writeSync(fd, data) { onWrite(fd, data.slice()); return data.length; } };
  for (const [name, act] of Object.entries(calls)) {
    fs[name] = (...args) => {
      const done = args.pop();
      let got;
      try { got = act(...args); } catch (err) { if (!err.code) throw err; return done(err); }
      done(null, got);
    };
  }
  return fs;
};
