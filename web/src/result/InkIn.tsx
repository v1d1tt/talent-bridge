import type { JSX } from "@solidjs/web";
import { onSettled } from "solid-js";

/** Sheets this browser has already watched ink in (a convenience: lost storage only replays it). */
const SEEN = "tb.inked";

function seen(key: string): boolean {
  try {
    return (JSON.parse(localStorage.getItem(SEEN) ?? "[]") as string[]).includes(key);
  } catch {
    return false;
  }
}

function remember(key: string) {
  try {
    const list = (JSON.parse(localStorage.getItem(SEEN) ?? "[]") as string[]).filter((k) => k !== key);
    localStorage.setItem(SEEN, JSON.stringify([key, ...list].slice(0, 200)));
  } catch {
    /* no storage: the sheet inks in again next time, nothing else changes */
  }
}

/**
 * The sheet's signature motion (owner's choice, 2026-12-01): the cells ink
 * in one by one, faults last, the first time this sheet is seen, and only
 * once it is on screen. With reduced motion, no IntersectionObserver, or a
 * sheet seen before (`key`), every cell is simply there. The total is never
 * held back. Wraps the sheet in its scrollable, labelled region.
 */
export function InkIn(props: { class: string; region: string; key?: string; children?: JSX.Element }) {
  let box!: HTMLDivElement;
  onSettled(() => {
    const still = typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (still || typeof IntersectionObserver === "undefined" || (props.key && seen(props.key))) return;
    box.classList.add("ink-wait");
    const io = new IntersectionObserver(
      (entries) => {
        if (!entries.some((e) => e.isIntersecting)) return;
        box.classList.replace("ink-wait", "ink-go");
        if (props.key) remember(props.key);
        io.disconnect();
      },
      { threshold: 0.35 },
    );
    io.observe(box);
    return () => io.disconnect();
  });
  return (
    <div ref={box} class={props.class} tabindex="0" role="region" aria-label={props.region}>
      {props.children}
    </div>
  );
}
