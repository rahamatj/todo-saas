import type { FormEvent } from "react";
import { useForm } from "@inertiajs/react";
import { Field } from "./ui";

export default function WorkspaceNameForm({
  name,
  method,
  action,
  submitLabel,
}: {
  name: string;
  method: "post" | "put";
  action: string;
  submitLabel: string;
}) {
  const form = useForm({ name });

  function submit(event: FormEvent) {
    event.preventDefault();
    form[method](action);
  }

  return (
    <form className="panel stack narrow" onSubmit={submit}>
      <Field label="Workspace name" error={form.errors.name}>
        <input
          required
          maxLength={80}
          value={form.data.name}
          onChange={(event) => form.setData("name", event.target.value)}
        />
      </Field>
      <div className="actions">
        <button type="submit" disabled={form.processing}>
          {submitLabel}
        </button>
      </div>
    </form>
  );
}
