// Three dots in the running blue; small is the sidebar row's.
export function Wave({ small }: { small?: boolean }) {
  return (
    <span aria-hidden="true" className="flex flex-none items-center gap-1">
      {[0, 1, 2].map((i) => (
        <i
          key={i}
          style={{ animationDelay: `${i * 0.15}s` }}
          className={`rounded-full bg-running motion-safe:animate-wave ${small ? "size-1" : "size-1.75"}`}
        />
      ))}
    </span>
  );
}
