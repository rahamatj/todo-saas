export type Status = "todo" | "doing" | "done";
export type Priority = "low" | "medium" | "high";
export type Role = "owner" | "admin" | "member";

export type User = { id: number; name: string; email: string };

export type Workspace = {
  id: number;
  name: string;
  plan: "free" | "pro";
  role: Role;
};

export type Member = User & { role: Role };

export type Invitation = {
  id: number;
  email: string;
  role: Role;
  expiresAt: number;
};

/** An invitation as seen by the person opening its link. */
export type Invite = { token: string; email: string; workspace: string } | null;

export type Task = {
  id: number;
  title: string;
  description: string;
  status: Status;
  priority: Priority;
  dueDate: string;
  assigneeId: number | null;
  assigneeName: string;
};

export type TaskForm = Omit<Task, "id" | "assigneeName">;

/** Plan limits and usage. A limit of 0 means unlimited. */
export type Limits = { tasks: number; members: number };

export type SharedProps = {
  user: User | null;
  workspaces: Workspace[];
  workspace: Workspace | null;
  flash: { message?: string; error?: string; link?: string };
};

export const statuses: { value: Status; label: string }[] = [
  { value: "todo", label: "To do" },
  { value: "doing", label: "In progress" },
  { value: "done", label: "Done" },
];
