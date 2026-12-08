import Markdown from "react-markdown";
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

// MarkdownView is a markdown artifact as a document, with tables. Raw HTML is never parsed and
// images are never loaded, since a job's text may come from the web.
export function MarkdownView({ text }: { text: string }) {
  return (
    <div className="flex flex-col gap-3 text-[14px] leading-relaxed">
      <Markdown
        remarkPlugins={[remarkGfm]}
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
            <blockquote className="border-l-2 border-outline pl-3 text-muted" {...props} />
          ),
          hr: ({ node: _, ...props }) => <hr className="my-1 border-outline" {...props} />,
          pre: ({ node: _, ...props }) => (
            <pre
              className="overflow-x-auto rounded-lg bg-well px-3 py-2 font-mono text-[13px] [&_code]:bg-transparent [&_code]:p-0"
              {...props}
            />
          ),
          code: ({ node: _, ...props }) => (
            <code className="rounded bg-tile px-1 py-px font-mono text-[13px]" {...props} />
          ),
          table: ({ node: _, ...props }) => (
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-[13.5px]" {...props} />
            </div>
          ),
          th: ({ node: _, ...props }) => (
            <th className={`${cell} font-medium text-label`} {...props} />
          ),
          td: ({ node: _, ...props }) => <td className={cell} {...props} />,
          a: ({ node: _, ...props }) =>
            props.href === undefined ? (
              props.children
            ) : (
              <a
                target="_blank"
                rel="noreferrer"
                className="underline underline-offset-3 hover:text-muted"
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
