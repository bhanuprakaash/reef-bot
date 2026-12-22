const key = "reef.sidebar";

export const sidebarWidth = { least: 220, usual: 272, most: 420 };

export const clampWidth = (px: number) =>
  Math.round(Math.min(sidebarWidth.most, Math.max(sidebarWidth.least, px)));

export function readSidebarWidth() {
  try {
    return clampWidth(Number(localStorage.getItem(key)) || sidebarWidth.usual);
  } catch {
    return sidebarWidth.usual;
  }
}

export function saveSidebarWidth(px: number) {
  try {
    localStorage.setItem(key, String(px));
  } catch {
    // storage unavailable: the width lasts until the window closes
  }
}
