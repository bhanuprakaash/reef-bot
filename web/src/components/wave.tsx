// Wave is three soft dots: small and grey in a list, or 10 px in the bot's colour in its chat.
export function Wave({ colour }: { colour?: string }) {
  return (
    <span
      aria-hidden="true"
      className={`flex flex-none items-center ${colour ? "gap-1.5" : "gap-0.5"}`}
    >
      {[0, 1, 2].map((i) => (
        <i
          key={i}
          style={{ animationDelay: `${i * 0.15}s`, background: colour }}
          className={`rounded-full motion-safe:animate-wave ${colour ? "size-2.5" : "size-0.75 bg-muted"}`}
        />
      ))}
    </span>
  );
}
