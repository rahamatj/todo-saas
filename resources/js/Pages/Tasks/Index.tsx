import { useState, type DragEvent, type FormEvent } from "react";
import { Link, router, useForm } from "@inertiajs/react";
import AppLayout from "../../components/AppLayout";
import TaskFields from "../../components/TaskFields";
import { PageHeader, useShared } from "../../components/ui";
import { statuses } from "../../types";
import type { Limits, Member, Status, Task, TaskForm } from "../../types";

const emptyForm: TaskForm = {
  title: "",
  description: "",
  status: "todo",
  priority: "medium",
  dueDate: "",
  assigneeId: null,
};

function isOverdue(task: Task) {
  const now = new Date();
  const today = [
    now.getFullYear(),
    String(now.getMonth() + 1).padStart(2, "0"),
    String(now.getDate()).padStart(2, "0"),
  ].join("-");
  return task.status !== "done" && task.dueDate !== "" && task.dueDate < today;
}

function formatDate(date: string) {
  return new Date(`${date}T00:00:00`).toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    year: "numeric",
  });
}

export default function Index({
  tasks,
  members,
  limits,
}: {
  tasks: Task[];
  members: Member[];
  limits: Limits;
}) {
  const { workspace } = useShared();
  const base = `/w/${workspace!.id}/tasks`;
  const [adding, setAdding] = useState(false);
  const [search, setSearch] = useState("");
  const [assignee, setAssignee] = useState("");
  const [dropTarget, setDropTarget] = useState<Status | null>(null);
  const form = useForm<TaskForm>(emptyForm);

  const query = search.trim().toLowerCase();
  const visible = tasks.filter(
    (task) =>
      `${task.title} ${task.description}`.toLowerCase().includes(query) &&
      (assignee === "" || String(task.assigneeId ?? "none") === assignee),
  );

  function submit(event: FormEvent) {
    event.preventDefault();
    form.post(base, {
      preserveScroll: true,
      onSuccess: () => {
        form.reset();
        setAdding(false);
      },
    });
  }

  function move(id: number, status: Status) {
    router.patch(`${base}/${id}/status`, { status }, { preserveScroll: true });
  }

  function drop(event: DragEvent, status: Status) {
    event.preventDefault();
    setDropTarget(null);
    const task = tasks.find(
      (item) => String(item.id) === event.dataTransfer.getData("text/plain"),
    );
    if (task && task.status !== status) move(task.id, status);
  }

  function remove(task: Task) {
    if (window.confirm(`Delete "${task.title}"?`)) {
      router.delete(`${base}/${task.id}`, { preserveScroll: true });
    }
  }

  return (
    <AppLayout title="Tasks">
      <PageHeader eyebrow={workspace!.name} title="Tasks">
        <div className="actions">
          <span className="muted">
            {limits.tasks > 0
              ? `${tasks.length} of ${limits.tasks} tasks`
              : `${tasks.length} ${tasks.length === 1 ? "task" : "tasks"}`}
          </span>
          <button
            className={adding ? "secondary" : undefined}
            aria-expanded={adding}
            onClick={() => setAdding(!adding)}
          >
            {adding ? "Close" : "New task"}
          </button>
        </div>
      </PageHeader>

      {adding && (
        <form className="panel stack" onSubmit={submit}>
          <TaskFields
            data={form.data}
            errors={form.errors}
            members={members}
            onChange={(changes) => form.setData({ ...form.data, ...changes })}
          />
          <div className="actions">
            <button type="submit" disabled={form.processing}>
              Add task
            </button>
          </div>
        </form>
      )}

      <div className="filters">
        <input
          type="search"
          aria-label="Search tasks"
          placeholder="Search tasks"
          value={search}
          onChange={(event) => setSearch(event.target.value)}
        />
        <select
          aria-label="Filter by assignee"
          value={assignee}
          onChange={(event) => setAssignee(event.target.value)}
        >
          <option value="">Everyone</option>
          <option value="none">Unassigned</option>
          {members.map((member) => (
            <option key={member.id} value={member.id}>
              {member.name}
            </option>
          ))}
        </select>
      </div>

      <div className="board">
        {statuses.map(({ value, label }) => {
          const column = visible.filter((task) => task.status === value);
          return (
            <section
              key={value}
              aria-label={label}
              className={`column${dropTarget === value ? " column-target" : ""}`}
              onDragOver={(event) => {
                event.preventDefault();
                setDropTarget(value);
              }}
              onDragLeave={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
                  setDropTarget(null);
                }
              }}
              onDrop={(event) => drop(event, value)}
            >
              <h2>
                {label} <span className="muted">{column.length}</span>
              </h2>
              {column.length === 0 && (
                <p className="empty">
                  {tasks.length > 0 && visible.length === 0
                    ? "No matching tasks"
                    : "Nothing here"}
                </p>
              )}
              {column.map((task) => (
                <article
                  key={task.id}
                  className="task"
                  draggable
                  onDragStart={(event) =>
                    event.dataTransfer.setData("text/plain", String(task.id))
                  }
                >
                  <h3>{task.title}</h3>
                  {task.description && <p>{task.description}</p>}
                  <div className="tags">
                    {task.priority !== "medium" && (
                      <span className={`tag tag-${task.priority}`}>
                        {task.priority === "high" ? "High priority" : "Low priority"}
                      </span>
                    )}
                    {task.dueDate && (
                      <span className={`tag${isOverdue(task) ? " tag-high" : ""}`}>
                        {isOverdue(task) ? "Overdue: " : "Due "}
                        {formatDate(task.dueDate)}
                      </span>
                    )}
                    {task.assigneeName && <span className="tag">{task.assigneeName}</span>}
                  </div>
                  <div className="task-actions">
                    <select
                      aria-label={`Status of ${task.title}`}
                      value={task.status}
                      onChange={(event) => move(task.id, event.target.value as Status)}
                    >
                      {statuses.map((status) => (
                        <option key={status.value} value={status.value}>
                          {status.label}
                        </option>
                      ))}
                    </select>
                    <Link
                      href={`${base}/${task.id}/edit`}
                      aria-label={`Edit ${task.title}`}
                    >
                      Edit
                    </Link>
                    <button
                      className="text danger"
                      aria-label={`Delete ${task.title}`}
                      onClick={() => remove(task)}
                    >
                      Delete
                    </button>
                  </div>
                </article>
              ))}
            </section>
          );
        })}
      </div>
    </AppLayout>
  );
}
