import { useNavigate } from "@solidjs/router";
import { createEffect, createMemo, createSignal, For, Show } from "solid-js";
import { day, layout, nearest, Y_TICKS, type Dot, type Frame, type TrendPoint } from "../history";
import { messages as m } from "../messages";

const t = m.history;
const HEIGHT = 220;
const MARGIN = { left: 40, right: 40, top: 12, bottom: 44 };

/**
 * The score trend of one shot and view, drawn as a plain ink line (hand-built
 * SVG, docs/learning/08.md). The y axis is always the whole score scale,
 * 0-100. The x axis is session order, so a busy day does not bunch its
 * sessions into one spot. Each point opens its session (click, or Enter
 * on keyboard focus); focus shows the same readout as the pointer. The table below the chart
 * holds every value, so nothing needs a pointer.
 */
export function TrendChart(props: { points: TrendPoint[]; label: string }) {
  const [box, setBox] = createSignal<HTMLDivElement>();
  const [width, setWidth] = createSignal(640);
  const [active, setActive] = createSignal<Dot>();
  const navigate = useNavigate();

  createEffect(
    () => box(),
    (el) => {
      if (!el || typeof ResizeObserver === "undefined") return;
      const ro = new ResizeObserver(([e]) => {
        if (e) setWidth(Math.max(280, Math.round(e.contentRect.width)));
      });
      ro.observe(el);
      return () => ro.disconnect();
    },
  );

  const frame = (): Frame => ({ width: width(), height: HEIGHT, ...MARGIN });
  const geo = createMemo(() => layout(props.points, frame()));
  const last = () => geo().dots[geo().dots.length - 1];
  const first = () => geo().dots[0];

  function onMove(e: PointerEvent) {
    const svg = e.currentTarget as SVGSVGElement;
    const r = svg.getBoundingClientRect();
    setActive(nearest(geo().dots, ((e.clientX - r.left) / r.width) * width()));
  }

  return (
    <div class="trend" ref={setBox}>
      <p class="trend__ylabel note">{t.axisY}</p>
      <svg
        class="trend__svg"
        width={width()}
        height={HEIGHT}
        viewBox={`0 0 ${width()} ${HEIGHT}`}
        role="group"
        aria-label={props.label}
        onPointerMove={onMove}
        onPointerLeave={() => setActive(undefined)}
      >
        <For each={Y_TICKS}>
          {(tick) => (
            <g class="trend__grid">
              <line x1={MARGIN.left} x2={width() - MARGIN.right} y1={geo().y(tick)} y2={geo().y(tick)} />
              <text x={MARGIN.left - 8} y={geo().y(tick)} dy="0.32em" text-anchor="end">
                {tick}
              </text>
            </g>
          )}
        </For>
        <text class="trend__axis" x={MARGIN.left} y={HEIGHT - 4}>
          {t.axisX}
        </text>
        <Show when={first()}>
          {(d) => (
            <text class="trend__tick" x={d().x} y={HEIGHT - MARGIN.bottom + 18} text-anchor={geo().dots.length === 1 ? "middle" : "start"}>
              {day(d().point.created_at)}
            </text>
          )}
        </Show>
        <Show when={geo().dots.length > 1 && last()}>
          {(d) => (
            <text class="trend__tick" x={d().x} y={HEIGHT - MARGIN.bottom + 18} text-anchor="end">
              {day(d().point.created_at)}
            </text>
          )}
        </Show>
        <Show when={active()}>{(d) => <line class="trend__crosshair" x1={d().x} x2={d().x} y1={MARGIN.top} y2={HEIGHT - MARGIN.bottom} />}</Show>
        <path class="trend__line" d={geo().path} />
        <For each={geo().dots}>
          {(d) => (
            // A <g> with the link role: an <a> written here would be made as
            // an HTML element, and its circles would not draw.
            <g
              class="trend__point"
              role="link"
              tabindex="0"
              aria-label={t.point(d.n, day(d.point.created_at), d.point.score)}
              onClick={() => navigate(`/analyses/${d.point.id}`)}
              onKeyDown={(e) => {
                if (e.key === "Enter") navigate(`/analyses/${d.point.id}`);
              }}
              onFocus={() => setActive(d)}
              onBlur={() => setActive(undefined)}
            >
              <circle class="trend__hit" cx={d.x} cy={d.y} r="12" />
              <circle class="trend__dot" cx={d.x} cy={d.y} r="4" />
            </g>
          )}
        </For>
        <Show when={last()}>
          {(d) => (
            <text class="trend__end" x={d().x + 8} y={d().y} dy="0.32em">
              {d().point.score}
            </text>
          )}
        </Show>
      </svg>
      <Show when={active()}>
        {(d) => (
          <div
            class="trend__tip"
            aria-hidden="true"
            style={{ left: `${Math.min(Math.max(d().x, 70), width() - 70)}px`, top: `${Math.max(d().y - 12, 0)}px` }}
          >
            <strong>{d().point.score}</strong>
            <span>
              {t.sessionCol} {d().n} · {day(d().point.created_at)}
            </span>
          </div>
        )}
      </Show>
    </div>
  );
}
