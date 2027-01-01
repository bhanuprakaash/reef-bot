import { gfmTableFromMarkdown } from "mdast-util-gfm-table";
import { gfmTable } from "micromark-extension-gfm-table";
import Markdown from "react-markdown";
import { Icon } from "@/components/icons";
import { GitHubLogo, SlackLogo } from "@/components/logos";
import { tableParts } from "@/components/markdown-view";

// Headings, indented code and raw HTML are never parsed, so they show as the bot typed them. Of
// GitHub's additions only tables are: the rest would turn a bare URL or a ~ in the text into markup.
function plain(this: { data(): object }) {
  const data = this.data() as {
    micromarkExtensions?: object[];
    fromMarkdownExtensions?: object[];
  };
  data.fromMarkdownExtensions = [...(data.fromMarkdownExtensions ?? []), gfmTableFromMarkdown()];
  data.micromarkExtensions = [
    ...(data.micromarkExtensions ?? []),
    gfmTable(),
    {
      disable: {
        null: ["headingAtx", "setextUnderline", "codeIndented", "htmlFlow", "htmlText"],
      },
    },
  ];
}

const toSlack = (url: string) => /^https?:\/\/([\w-]+\.)*slack\.com(\/|$)/i.test(url);
const toGitHub = (url: string) => /^https?:\/\/([\w-]+\.)*github\.com(\/|$)/i.test(url);
const siteLogo = (url: string) => (toSlack(url) ? SlackLogo : toGitHub(url) ? GitHubLogo : null);

const allowed = "p strong em code pre a ul ol li blockquote hr table thead tbody tr th td".split(
  " ",
);

export function BotText({ text }: { text: string }) {
  return (
    <div className="flex flex-col gap-2">
      <Markdown
        remarkPlugins={[plain]}
        allowedElements={allowed}
        unwrapDisallowed
        urlTransform={(url) => (/^(https?|mailto):/i.test(url) ? url : null)}
        components={{
          ...tableParts,
          p: ({ node: _, ...props }) => <p className="whitespace-pre-wrap" {...props} />,
          ul: ({ node: _, ...props }) => <ul className="list-disc pl-5" {...props} />,
          ol: ({ node: _, ...props }) => <ol className="list-decimal pl-5" {...props} />,
          blockquote: ({ node: _, ...props }) => (
            <blockquote
              className="flex flex-col gap-2 border-l-2 border-line-2 pl-3 text-ink-2"
              {...props}
            />
          ),
          hr: ({ node: _, ...props }) => <hr className="my-1 border-line-2" {...props} />,
          // flex-none: a long line's scrollbar takes its height from the last line in WebKit otherwise.
          pre: ({ node: _, ...props }) => (
            <pre
              className="flex-none overflow-x-auto rounded-lg bg-s0 px-3 py-2 font-mono text-code [&_code]:bg-transparent [&_code]:p-0"
              {...props}
            />
          ),
          code: ({ node: _, ...props }) => (
            <code className="rounded bg-s3 px-1 py-px font-mono text-code" {...props} />
          ),
          a: ({ node: _, ...props }) => {
            if (props.href === undefined) return props.children;
            const Logo = siteLogo(props.href);
            return /^mailto:/i.test(props.href) ? (
              <a
                target="_blank"
                rel="noreferrer"
                className="underline underline-offset-3 hover:text-ink-2"
                {...props}
              />
            ) : (
              <a
                target="_blank"
                rel="noreferrer"
                className="relative pl-4.5 font-medium underline-offset-3 hover:underline"
                {...props}
              >
                <span className="absolute top-0.75 left-0">
                  {Logo ? <Logo size={14} /> : <Icon name="globe" size={14} className="text-ok" />}
                </span>
                {props.children}
              </a>
            );
          },
        }}
      >
        {text}
      </Markdown>
    </div>
  );
}
