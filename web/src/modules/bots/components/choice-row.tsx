import { Segmented } from "@/components/segmented";
import { RowText, rowClass } from "@/components/settings-ui";

export const models = [
  { value: "sonnet", label: "Sonnet" },
  { value: "opus", label: "Opus" },
  { value: "haiku", label: "Haiku" },
];

export const efforts = [
  { value: "low", label: "Low" },
  { value: "medium", label: "Medium" },
  { value: "high", label: "High" },
];

export function ChoiceRow({
  title,
  value,
  choices,
  onChange,
}: {
  title: string;
  value: string;
  choices: { value: string; label: string }[];
  onChange: (value: string) => void;
}) {
  return (
    <div className={rowClass}>
      <RowText title={title} />
      <Segmented
        label={title}
        value={value}
        choices={choices}
        onChange={onChange}
        className="flex w-56 rounded-full bg-well p-1"
      />
    </div>
  );
}
