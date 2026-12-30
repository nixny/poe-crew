// How a key of the overlay is called: the app keeps "Ctrl+PageUp" or "Mouse4" (hotkeys.go), the player reads "Ctrl+Bild auf".
'use strict';

const KEY_WORDS = {
  de: { Ctrl: 'Strg', Shift: 'Umschalt', Insert: 'Einfg', Delete: 'Entf', Home: 'Pos1', End: 'Ende', PageUp: 'Bild auf', PageDown: 'Bild ab', ScrollLock: 'Rollen', Mouse: 'Maustaste' },
  en: { Insert: 'Ins', Delete: 'Del', PageUp: 'Page Up', PageDown: 'Page Down', ScrollLock: 'Scroll Lock', Mouse: 'Mouse' },
};
const KEY_CODES = /^F[1-9]$|^F1[0-9]$|^F2[0-4]$|^Num[0-9]$|^NumAdd$|^NumSubtract$|^NumMultiply$|^NumDivide$|^NumDecimal$|^Insert$|^Delete$|^Home$|^End$|^PageUp$|^PageDown$|^Pause$|^ScrollLock$/;
const NUM_SIGNS = { Add: '+', Subtract: '−', Multiply: '×', Divide: '÷', Decimal: ',' };
function keyWord(p, lang) {
  const w = KEY_WORDS[lang] || KEY_WORDS.en, m = /^(Mouse|Num)(\w+)$/.exec(p);
  if (!m) return w[p] || p;
  return m[1] === 'Num' ? 'Num ' + (NUM_SIGNS[m[2]] || m[2]) : w.Mouse + ' ' + m[2];
}
// keyOf is the key of a pressed button or key as the app keeps it, without its modifiers; "" if it cannot be one.
function keyOf(e) {
  if (e.type === 'mousedown') return e.button === 1 ? 'Mouse3' : e.button > 2 ? 'Mouse' + (e.button + 1) : '';
  // Windows knows a letter by what stands on the key, a Mac by its place (on a German keyboard Y and Z are the other way round).
  if (!/^Mac/.test(navigator.platform) && (e.keyCode >= 48 && e.keyCode <= 57 || e.keyCode >= 65 && e.keyCode <= 90)) return String.fromCharCode(e.keyCode);
  const c = (e.code || '').replace('Numpad', 'Num'), m = /^(Key|Digit)(.)$/.exec(c);
  if (m) return m[2];
  // Without Num Lock (on Windows also with Shift) the number pad is the other keys: what it sends counts.
  const sent = /^Num[0-9D]/.test(c) && c !== 'NumDivide' && (e.key || '').length > 1 ? e.key : c;
  return KEY_CODES.test(sent) ? sent : '';
}
