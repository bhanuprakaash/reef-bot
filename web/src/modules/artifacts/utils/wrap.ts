// wrap breaks text into at most `lines` lines no wider than max, as measure says; what doesn't fit
// ends in "…". SVG has no wrapping or cutting of its own.
export function wrap(text: string, max: number, lines: number, measure: (s: string) => number) {
  const out: string[] = [];
  let rest = text.trim();
  while (rest && out.length < lines) {
    if (measure(rest) <= max) {
      out.push(rest);
      break;
    }
    // By code points, so a surrogate pair is never split, and no more than a line can hold: measuring
    // a very long text a character at a time freezes the window.
    const chars = Array.from(rest.slice(0, 300));
    let fits = chars.length;
    if (out.length === lines - 1) {
      while (fits > 1 && measure(`${chars.slice(0, fits).join("").trimEnd()}…`) > max) fits--;
      out.push(`${chars.slice(0, fits).join("").trimEnd()}…`);
      break;
    }
    while (fits > 1 && measure(chars.slice(0, fits).join("")) > max) fits--;
    const head = chars.slice(0, fits).join("");
    // Break at the last space that fits; a word longer than the line is broken where it must be.
    const space = chars[fits] === " " ? head.length : head.lastIndexOf(" ");
    const line = space > 0 ? head.slice(0, space) : head;
    out.push(line.trimEnd());
    rest = rest.slice(line.length).trimStart();
  }
  return out;
}

const canvas = document.createElement("canvas");

// textWidth is how wide text is in the app's font at a size in pixels.
export function textWidth(text: string, size: number) {
  const ink = canvas.getContext("2d");
  if (!ink) return text.length * size * 0.6;
  ink.font = `${size}px "Geist Variable", -apple-system, sans-serif`;
  return ink.measureText(text).width;
}
