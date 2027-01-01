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
  "input",
];

const cell = "border-b border-line px-3 py-2 text-left align-top";

// A table too wide for its place scrolls, so none of its words is cut in two to make it fit. flex-none
// as for pre below.
export const tableParts: Components = {
  table: ({ node: _, ...props }) => (
    <div className="flex-none overflow-x-auto">
      <table className="w-full border-collapse text-13 [overflow-wrap:normal]" {...props} />
    </div>
  ),
  th: ({ node: _, ...props }) => <th className={`${cell} font-medium text-ink-2`} {...props} />,
  td: ({ node: _, ...props }) => <td className={cell} {...props} />,
};

type Tree = { type?: string; value?: string; children?: Tree[] };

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

// A line break in the text is one on the page too, also inside a list item.
const keepLines = () => (tree: Tree) => {
  tree.children = tree.children?.flatMap<Tree>((node) => {
    keepLines()(node);
    if (node.type !== "text" || !node.value?.includes("\n")) return node;
    return node.value
      .split("\n")
      .flatMap((value, i) => [...(i > 0 ? [{ type: "break" }] : []), { type: "text", value }]);
  });
};

// MarkdownView is a markdown artifact, or a job's report, as a document, with tables. Raw HTML is
// never parsed and images are never loaded, since a job's text may come from the web. preview is for
// a card that is a link itself: a link in the text is drawn as its words, and one that nests past
// deepest throws. lines keeps the text's own line breaks, which a document's wrapped lines don't want.
export function MarkdownView({
  text,
  preview,
  lines,
}: {
  text: string;
  preview?: boolean;
  lines?: boolean;
}) {
  return (
    <div className="flex flex-col gap-3 text-sm leading-relaxed">
      <Markdown
        remarkPlugins={lines ? [remarkGfm, keepLines] : [remarkGfm]}
        rehypePlugins={preview ? [shallow] : []}
        allowedElements={allowed}
        unwrapDisallowed
        urlTransform={(url) => (/^(https?|mailto):/i.test(url) ? url : null)}
        components={{
          h1: ({ node: _, ...props }) => <h1 className="mt-2 text-xl font-medium" {...props} />,
          h2: ({ node: _, ...props }) => <h2 className="mt-2 text-base font-medium" {...props} />,
          h3: ({ node: _, ...props }) => <h3 className="mt-1 font-medium" {...props} />,
          ul: ({ node: _, ...props }) => (
            <ul {...props} className="list-disc pl-5 [&>.task-list-item]:list-none" />
          ),
          ol: ({ node: _, ...props }) => <ol {...props} className="list-decimal pl-5" />,
          input: ({ node: _, ...props }) => <input {...props} className="mr-1 align-[-2px]" />,
          blockquote: ({ node: _, ...props }) => (
            <blockquote className="border-l-2 border-line-2 pl-3 text-ink-2" {...props} />
          ),
          hr: ({ node: _, ...props }) => <hr className="my-1 border-line-2" {...props} />,
          // flex-none: a long line's scrollbar takes its height from the last line in WebKit otherwise.
          pre: ({ node: _, ...props }) => (
            <pre
              className="flex-none overflow-x-auto rounded-lg bg-s2 px-3 py-2 font-mono text-13 [&_code]:bg-transparent [&_code]:p-0"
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
