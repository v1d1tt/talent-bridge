import { createSignal, Show } from "solid-js";
import { messages as m } from "../messages";

/**
 * A stored picture. One that does not load (a lost connection, an ended
 * signed URL) keeps a box in its place, with its description, instead of
 * collapsing the row.
 */
export function Picture(props: {
  src: string;
  alt: string;
  class?: string;
  width?: string;
  height?: string;
  lazy?: boolean;
}) {
  const [broken, setBroken] = createSignal(false);
  return (
    <Show
      when={!broken()}
      fallback={
        <span class={["picture-missing", props.class]} role="img" aria-label={props.alt}>
          {m.pictureMissing}
        </span>
      }
    >
      <img
        class={props.class}
        src={props.src}
        alt={props.alt}
        width={props.width}
        height={props.height}
        loading={props.lazy ? "lazy" : undefined}
        decoding="async"
        onError={() => setBroken(true)}
      />
    </Show>
  );
}
