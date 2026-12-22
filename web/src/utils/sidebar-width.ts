import { SidebarLeast, SidebarMost } from "@/api.gen";

export const usualSidebarWidth = 272;

export const clampWidth = (px: number) =>
  Math.round(Math.min(SidebarMost, Math.max(SidebarLeast, px)));
