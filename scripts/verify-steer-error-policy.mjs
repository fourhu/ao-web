#!/usr/bin/env node
import fs from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';

const appPath = path.resolve('internal/web/ui/app.js');
const src = fs.readFileSync(appPath, 'utf8');

function dummyEl() {
  return {
    textContent: '',
    value: '',
    disabled: false,
    innerHTML: '',
    className: '',
    addEventListener() {},
    appendChild() {},
    removeChild() {},
    setAttribute() {},
    getAttribute() { return null; },
    classList: {
      add() {},
      remove() {},
      contains() { return false; },
    },
    style: {},
  };
}

const sandbox = {
  console,
  setTimeout,
  clearTimeout,
  setInterval,
  clearInterval,
  fetch: async () => ({ ok: true, text: async () => '{}' }),
  document: {
    getElementById() { return dummyEl(); },
    createElement() { return dummyEl(); },
    createDocumentFragment() { return { appendChild() {} }; },
    addEventListener() {},
  },
  window: {
    addEventListener() {},
  },
};

vm.createContext(sandbox);
vm.runInContext(src, sandbox, { filename: appPath });

const run = (code) => vm.runInContext(code, sandbox);

const hint409 = run(`formatErrorHint(new ApiError('conflict', 409, {code:'CHAT_STEER_UNCERTAIN', requestId:'r-1'}), {kind:'steer-or-send'})`);
const hint501 = run(`formatErrorHint(new ApiError('not implemented', 501, {code:'NOT_IMPLEMENTED', requestId:'r-2'}), {kind:'steer-or-send'})`);

function assert(cond, msg) {
  if (!cond) {
    console.error('ASSERT FAIL:', msg);
    process.exit(1);
  }
}

assert(hint409 && hint409.tryFallback === false, '409 CHAT_STEER_UNCERTAIN must not auto-fallback/replay');
assert(hint501 && hint501.tryFallback === true, '501 on steer-or-send should allow one fallback to /send');

console.log('PASS verify-steer-error-policy');
console.log('hint409=', JSON.stringify(hint409));
console.log('hint501=', JSON.stringify(hint501));
