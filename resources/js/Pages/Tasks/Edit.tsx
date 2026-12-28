import type { FormEvent } from "react";
import { Link, useForm } from "@inertiajs/react";
import AppLayout from "../../components/AppLayout";
import TaskFields from "../../components/TaskFields";
import { PageHeader, useShared } from "../../components/ui";
import type { Member, Task, TaskForm } from "../../types";

export default function Edit({ task, members }: { task: Task; members: Member[] }) {
  const { workspace } = useShared();
  const board = `/w/${workspace!.id}/tasks`;
  const form = useForm<TaskForm>({
    title: task.title,
    description: task.description,
    status: task.status,
    priority: task.priority,
    dueDate: task.dueDate,
    assigneeId: task.assigneeId,
  });

  function submit(event: FormEvent) {
    event.preventDefault();
    form.put(`${board}/${task.id}`);
  }

  return (
    <AppLayout title="Edit task">
      <PageHeader eyebrow={workspace!.name} title="Edit task" />
      <form className="panel stack narrow" onSubmit={submit}>
        <TaskFields
          data={form.data}
          errors={form.errors}
          members={members}
          onChange={(changes) => form.setData({ ...form.data, ...changes })}
        />
        <div className="actions">
          <button type="submit" disabled={form.processing}>
            Save changes
          </button>
          <Link href={board}>Cancel</Link>
        </div>
      </form>
    </AppLayout>
  );
}
