import Markdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";

const allowed = [
  "h1",
  "h2",
  "h3",
  "h4",
  "h5",
  "h6",
  "p",
  "br",
  "strong",
  "em",
  "del",
  "code",
  "pre",
  "a",
  "ul",
  "ol",
  "li",
  "blockquote",
  "hr",
  "table",
  "thead",
  "tbody",
  "tr",
  "th",
  "td",
];

const cell = "border-b border-line px-3 py-2 text-left align-top";

// A table too wide for its place scrolls, so none of its words is cut in two to make it fit.
export const tableParts: Components = {
  table: ({ node: _, ...props }) => (
    <div className="overflow-x-auto">
      <table className="w-full border-collapse text-13 [overflow-wrap:normal]" {...props} />
    </div>
  ),
  th: ({ node: _, ...props }) => <th className={`${cell} font-medium text-ink-2`} {...props} />,
  td: ({ node: _, ...props }) => <td className={cell} {...props} />,
};

type Tree = { children?: Tree[] };

// A line of a few thousand ">" nests as deep, which crashes the window as it is laid out. The owner
// opens a file by choice, but a card draws by itself, so there it is an error, which costs the card its
// preview.
const deepest = 24;
const shallow = () => (tree: Tree) => {
  let level = [tree];
  for (let depth = 0; level.length > 0; depth++) {
    if (depth > deepest) throw new Error("markdown nests too deep to preview");
    level = level.flatMap((node) => node.children ?? []);
  }
};

// MarkdownView is a markdown artifact, or a job's report, as a document, with tables. Raw HTML is never parsed and
// images are never loaded, since a job's text may come from the web. preview is for a card that is
// a link itself: a link in the text is drawn as its words, and one that nests past deepest throws.
export function MarkdownView({ text, preview }: { text: string; preview?: boolean }) {
  return (
    <div className="flex flex-col gap-3 text-sm leading-relaxed">
      <Markdown
        remarkPlugins={[remarkGfm]}
        rehypePlugins={preview ? [shallow] : []}
        allowedElements={allowed}
        unwrapDisallowed
        urlTransform={(url) => (/^(https?|mailto):/i.test(url) ? url : null)}
        components={{
          h1: ({ node: _, ...props }) => <h1 className="mt-2 text-xl font-medium" {...props} />,
          h2: ({ node: _, ...props }) => <h2 className="mt-2 text-base font-medium" {...props} />,
          h3: ({ node: _, ...props }) => <h3 className="mt-1 font-medium" {...props} />,
          ul: ({ node: _, ...props }) => <ul className="list-disc pl-5" {...props} />,
          ol: ({ node: _, ...props }) => <ol className="list-decimal pl-5" {...props} />,
          blockquote: ({ node: _, ...props }) => (
            <blockquote className="border-l-2 border-line-2 pl-3 text-ink-2" {...props} />
          ),
          hr: ({ node: _, ...props }) => <hr className="my-1 border-line-2" {...props} />,
          pre: ({ node: _, ...props }) => (
            <pre
              className="overflow-x-auto rounded-lg bg-s2 px-3 py-2 font-mono text-13 [&_code]:bg-transparent [&_code]:p-0"
              {...props}
            />
          ),
          code: ({ node: _, ...props }) => (
            <code className="rounded bg-s3 px-1 py-px font-mono text-13" {...props} />
          ),
          ...tableParts,
          a: ({ node: _, ...props }) =>
            props.href === undefined || preview ? (
              props.children
            ) : (
              <a
                target="_blank"
                rel="noreferrer"
                className="underline underline-offset-3 hover:text-ink-2"
                {...props}
              />
            ),
        }}
      >
        {text}
      </Markdown>
    </div>
  );
}
