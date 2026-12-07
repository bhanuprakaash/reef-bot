import { parseCsv } from "@/modules/artifacts/utils/csv";

// A job's file may have many thousands of rows; the page shows the first of them.
const shown = 1000;
const head = "border-b border-line px-3 py-2 text-left font-medium text-label";
const cell = "border-b border-line px-3 py-2 align-top";

// CsvView is a CSV artifact as a table, its first row the header. Cells and rows have no id and
// never reorder.
export function CsvView({ text }: { text: string }) {
  const [titles = [], ...rows] = parseCsv(text);
  return (
    <div className="flex flex-col gap-2">
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-[13.5px]">
          <thead>
            <tr>
              {titles.map((t, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: see CsvView
                <th key={i} className={head}>
                  {t}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.slice(0, shown).map((row, r) => (
              // biome-ignore lint/suspicious/noArrayIndexKey: see CsvView
              <tr key={r}>
                {row.map((c, i) => (
                  // biome-ignore lint/suspicious/noArrayIndexKey: see CsvView
                  <td key={i} className={cell}>
                    {c}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {rows.length > shown && (
        <p className="text-[12.5px] text-label">
          Showing the first {shown} of {rows.length} rows. Show in Finder has the rest.
        </p>
      )}
    </div>
  );
}
