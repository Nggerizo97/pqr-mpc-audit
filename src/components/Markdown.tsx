import { Fragment, type ReactNode } from "react";

// Renders the small Markdown subset used in approved responses (bold, italic,
// bullet and numbered lists, headings, paragraphs) as React elements. Nothing
// is injected as HTML, so the response text cannot add markup or scripts.

function inline(text: string, key: string): ReactNode[] {
  const out: ReactNode[] = [];
  const re = /\*\*(.+?)\*\*|__(.+?)__|\*([^*\s][^*]*?)\*/g;
  let last = 0;
  let m: RegExpExecArray | null;
  let i = 0;
  while ((m = re.exec(text))) {
    if (m.index > last) out.push(text.slice(last, m.index));
    if (m[1] ?? m[2]) out.push(<strong key={`${key}-${i++}`}>{m[1] ?? m[2]}</strong>);
    else out.push(<em key={`${key}-${i++}`}>{m[3]}</em>);
    last = re.lastIndex;
  }
  if (last < text.length) out.push(text.slice(last));
  return out;
}

export function Markdown({ text, className }: { text: string; className?: string }) {
  const blocks: ReactNode[] = [];
  let para: string[] = [];
  let list: { ordered: boolean; items: string[] } | null = null;
  const flush = () => {
    const k = `b${blocks.length}`;
    if (para.length) {
      blocks.push(
        <p key={k} className="mb-3">
          {para.map((l, i) => <Fragment key={i}>{i > 0 && <br />}{inline(l, `${k}-${i}`)}</Fragment>)}
        </p>,
      );
      para = [];
    }
    if (list) {
      const items = list.items.map((it, i) => <li key={i}>{inline(it, `${k}-li${i}`)}</li>);
      blocks.push(list.ordered
        ? <ol key={k + "l"} className="mb-3 list-decimal space-y-1 pl-6">{items}</ol>
        : <ul key={k + "l"} className="mb-3 list-disc space-y-1 pl-6">{items}</ul>);
      list = null;
    }
  };
  for (const raw of text.replace(/\r\n/g, "\n").split("\n")) {
    const line = raw.trim();
    const bullet = /^[-*+]\s+(.*)$/.exec(line);
    const num = /^\d{1,3}[.)]\s+(.*)$/.exec(line);
    const heading = /^#{1,6}\s+(.*)$/.exec(line);
    if (!line || /^(-{3,}|\*{3,}|_{3,})$/.test(line)) {
      flush();
    } else if (heading) {
      flush();
      blocks.push(<p key={`h${blocks.length}`} className="mb-2 mt-4 font-semibold">{inline(heading[1], `h${blocks.length}`)}</p>);
    } else if (bullet || num) {
      if (para.length) flush(); // a paragraph never coexists with an open list
      const ordered = !!num;
      if (list && list.ordered !== ordered) flush();
      list ??= { ordered, items: [] };
      list.items.push((bullet ?? num)![1]);
    } else {
      if (list) flush();
      para.push(line);
    }
  }
  flush();
  return <div className={className}>{blocks}</div>;
}
