import AppLayout from "../../components/AppLayout";
import WorkspaceNameForm from "../../components/WorkspaceNameForm";
import { PageHeader } from "../../components/ui";

export default function New() {
  return (
    <AppLayout title="New workspace">
      <PageHeader eyebrow="Workspaces" title="New workspace" />
      <WorkspaceNameForm
        name=""
        method="post"
        action="/workspaces"
        submitLabel="Create workspace"
      />
    </AppLayout>
  );
}
