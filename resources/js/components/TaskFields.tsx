import type { Member, TaskForm } from "../types";
import { statuses } from "../types";
import { Field } from "./ui";

export default function TaskFields({
  data,
  errors,
  members,
  onChange,
}: {
  data: TaskForm;
  errors: Partial<Record<keyof TaskForm, string>>;
  members: Member[];
  onChange: (changes: Partial<TaskForm>) => void;
}) {
  return (
    <>
      <Field label="Title" error={errors.title}>
        <input
          value={data.title}
          maxLength={200}
          onChange={(event) => onChange({ title: event.target.value })}
        />
      </Field>
      <Field label="Description" error={errors.description}>
        <textarea
          value={data.description}
          rows={3}
          maxLength={5000}
          onChange={(event) => onChange({ description: event.target.value })}
        />
      </Field>
      <div className="field-grid">
        <Field label="Status" error={errors.status}>
          <select
            value={data.status}
            onChange={(event) =>
              onChange({ status: event.target.value as TaskForm["status"] })
            }
          >
            {statuses.map(({ value, label }) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </select>
        </Field>
        <Field label="Priority" error={errors.priority}>
          <select
            value={data.priority}
            onChange={(event) =>
              onChange({ priority: event.target.value as TaskForm["priority"] })
            }
          >
            <option value="low">Low</option>
            <option value="medium">Medium</option>
            <option value="high">High</option>
          </select>
        </Field>
        <Field label="Due date" error={errors.dueDate}>
          <input
            type="date"
            value={data.dueDate}
            onChange={(event) => onChange({ dueDate: event.target.value })}
          />
        </Field>
        <Field label="Assignee" error={errors.assigneeId}>
          <select
            value={data.assigneeId ?? ""}
            onChange={(event) =>
              onChange({
                assigneeId: event.target.value ? Number(event.target.value) : null,
              })
            }
          >
            <option value="">Unassigned</option>
            {members.map((member) => (
              <option key={member.id} value={member.id}>
                {member.name}
              </option>
            ))}
          </select>
        </Field>
      </div>
    </>
  );
}
