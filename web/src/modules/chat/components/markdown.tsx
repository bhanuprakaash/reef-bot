import Markdown from "react-markdown";

// Headings, indented code and raw HTML are never parsed, so they show as the bot typed them.
function plain(this: { data(): object }) {
  const data = this.data() as { micromarkExtensions?: object[] };
  data.micromarkExtensions = [
    ...(data.micromarkExtensions ?? []),
    {
      disable: {
        null: ["headingAtx", "setextUnderline", "codeIndented", "htmlFlow", "htmlText"],
      },
    },
  ];
}

const allowed = ["p", "strong", "em", "code", "pre", "a", "ul", "ol", "li", "blockquote", "hr"];

export function BotText({ text }: { text: string }) {
  return (
    <div className="flex flex-col gap-2">
      <Markdown
        remarkPlugins={[plain]}
        allowedElements={allowed}
        unwrapDisallowed
        urlTransform={(url) => (/^(https?|mailto):/i.test(url) ? url : null)}
        components={{
          p: ({ node: _, ...props }) => <p className="whitespace-pre-wrap" {...props} />,
          ul: ({ node: _, ...props }) => <ul className="list-disc pl-5" {...props} />,
          ol: ({ node: _, ...props }) => <ol className="list-decimal pl-5" {...props} />,
          blockquote: ({ node: _, ...props }) => (
            <blockquote
              className="flex flex-col gap-2 border-l-2 border-outline pl-3 text-muted"
              {...props}
            />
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
