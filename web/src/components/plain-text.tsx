import { memo } from "react";
import Markdown from "react-markdown";
import remarkGfm from "remark-gfm";

type Node = {
  type: string;
  value?: string;
  properties?: { alt?: string };
  children?: Node[];
};

const words = (n: Node): string =>
  n.value ?? n.properties?.alt ?? (n.children ?? []).map(words).join("");

// One line of text in place of the whole page. A message of marks alone, such as "---", stays as typed.
function flatten(raw: string) {
  return (tree: Node) => {
    const line = words(tree).replace(/\s+/g, " ").trim();
    tree.children = [{ type: "text", value: line || raw }];
  };
}

// PlainText is a message's words on one line, without the marks of its Markdown: a link is its
// text. Memoized, as a sidebar draws one for each bot whenever any of them changes.
export const PlainText = memo(function PlainText({ text }: { text: string }) {
  return (
    <Markdown
      remarkPlugins={[[remarkGfm, { singleTilde: false }]]}
      rehypePlugins={[[flatten, text]]}
    >
      {text}
    </Markdown>
  );
});
