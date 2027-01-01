// An in-memory file system with the few calls Go's os package makes under
// GOOS=js. Load it before wasm_exec.js, which otherwise installs a stub that
// refuses everything. Nothing here touches the visitor's device.
(() => {
  const C = { O_RDONLY: 0, O_WRONLY: 1, O_RDWR: 2, O_CREAT: 64, O_EXCL: 128, O_TRUNC: 512, O_APPEND: 1024, O_DIRECTORY: 65536 };
  const fail = (code) => Object.assign(new Error(code), { code });
  const now = () => Date.now();
  let ino = 1;
  const dir = () => ({ ino: ino++, kids: new Map(), mtime: now(), mode: 0o40700 });
  const file = () => ({ ino: ino++, data: new Uint8Array(0), size: 0, mtime: now(), mode: 0o100600 });
  const root = dir();
  const fds = new Map();
  let nextFd = 3;
  const parts = (p) => {
    const out = [];
    for (const s of String(p).split("/")) {
      if (s === "..") out.pop();
      else if (s && s !== ".") out.push(s);
    }
    return out;
  };
  const find = (p) => {
    let n = root;
    for (const s of parts(p)) {
      if (!n.kids) throw fail("ENOTDIR");
      n = n.kids.get(s);
      if (!n) throw fail("ENOENT");
    }
    return n;
  };
  const parent = (p) => {
    const a = parts(p);
    const name = a.pop();
    if (!name) throw fail("EEXIST");
    const d = find(a.join("/"));
    if (!d.kids) throw fail("ENOTDIR");
    return [d, name];
  };
  const size = (n) => (n.kids ? 0 : n.size);
  const stat = (n) => ({
    dev: 1, ino: n.ino, mode: n.mode, nlink: 1, uid: 0, gid: 0, rdev: 0, size: size(n), blksize: 4096, blocks: Math.ceil(size(n) / 512),
    atimeMs: n.mtime, mtimeMs: n.mtime, ctimeMs: n.mtime, isDirectory: () => Boolean(n.kids),
  });
  const resize = (n, want) => {
    if (want > n.data.length) {
      const d = new Uint8Array(Math.max(want, n.data.length * 2, 1024));
      d.set(n.data.subarray(0, n.size));
      n.data = d;
    } else if (want < n.size) n.data.fill(0, want, n.size);
    n.size = want;
    n.mtime = now();
  };
  const fd = (f) => fds.get(f) ?? (() => { throw fail("EBADF"); })();
  const ops = {
    open(p, flags, mode) {
      let n;
      try { n = find(p); } catch (e) {
        if (e.code !== "ENOENT" || !(flags & C.O_CREAT)) throw e;
        const [d, name] = parent(p);
        n = file();
        n.mode = 0o100000 | (mode & 0o777);
        d.kids.set(name, n);
        flags &= ~C.O_EXCL;
      }
      if (flags & C.O_EXCL && flags & C.O_CREAT) throw fail("EEXIST");
      if (n.kids && flags & 3) throw fail("EISDIR");
      if (!n.kids && flags & C.O_DIRECTORY) throw fail("ENOTDIR");
      if (flags & C.O_TRUNC && !n.kids) resize(n, 0);
      fds.set(nextFd, { n, pos: 0, append: Boolean(flags & C.O_APPEND) });
      return nextFd++;
    },
    close(f) { fd(f); fds.delete(f); },
    read(f, buf, off, len, pos) {
      const h = fd(f);
      if (h.n.kids) throw fail("EISDIR");
      const at = pos ?? h.pos;
      const part = h.n.data.subarray(at, Math.min(at + len, h.n.size));
      buf.set(part, off);
      if (pos === null || pos === undefined) h.pos += part.length;
      return part.length;
    },
    write(f, buf, off, len, pos) {
      if (f === 1 || f === 2) { console.log(new TextDecoder().decode(buf.subarray(off, off + len)).trimEnd()); return len; }
      const h = fd(f);
      const at = pos ?? (h.append ? h.n.size : h.pos);
      if (at + len > h.n.size) resize(h.n, at + len);
      h.n.data.set(buf.subarray(off, off + len), at);
      h.n.mtime = now();
      if (pos === null || pos === undefined) h.pos = at + len;
      return len;
    },
    stat: (p) => stat(find(p)),
    lstat: (p) => stat(find(p)),
    fstat: (f) => stat(fd(f).n),
    mkdir(p, mode) {
      const [d, name] = parent(p);
      if (d.kids.has(name)) throw fail("EEXIST");
      const n = dir();
      n.mode = 0o40000 | (mode & 0o777);
      d.kids.set(name, n);
    },
    readdir(p) {
      const n = find(p);
      if (!n.kids) throw fail("ENOTDIR");
      return [...n.kids.keys()];
    },
    rename(a, b) {
      const [da, na] = parent(a);
      const n = da.kids.get(na);
      if (!n) throw fail("ENOENT");
      const [db, nb] = parent(b);
      da.kids.delete(na);
      db.kids.set(nb, n);
    },
    unlink(p) {
      const [d, name] = parent(p);
      const n = d.kids.get(name);
      if (!n) throw fail("ENOENT");
      if (n.kids) throw fail("EISDIR");
      d.kids.delete(name);
    },
    rmdir(p) {
      const [d, name] = parent(p);
      const n = d.kids.get(name);
      if (!n) throw fail("ENOENT");
      if (!n.kids) throw fail("ENOTDIR");
      if (n.kids.size) throw fail("ENOTEMPTY");
      d.kids.delete(name);
    },
    truncate: (p, len) => resize(find(p), len),
    ftruncate: (f, len) => resize(fd(f).n, len),
    fsync() {}, chmod() {}, fchmod() {}, utimes() {}, chown() {}, fchown() {}, lchown() {},
    link() { throw fail("ENOSYS"); }, symlink() { throw fail("ENOSYS"); }, readlink() { throw fail("EINVAL"); },
  };
  const fs = { constants: C, writeSync: (f, buf) => ops.write(f, buf, 0, buf.length, null) };
  for (const [name, op] of Object.entries(ops)) {
    fs[name] = (...args) => {
      const done = args.pop();
      let out;
      try { out = op(...args); } catch (e) { queueMicrotask(() => done(e.code ? e : fail("EIO"))); return; }
      queueMicrotask(() => done(null, out));
    };
  }
  globalThis.fs = fs;
})();
