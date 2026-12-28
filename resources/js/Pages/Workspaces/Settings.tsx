import AppLayout from "../../components/AppLayout";
import WorkspaceNameForm from "../../components/WorkspaceNameForm";
import { PageHeader, useShared } from "../../components/ui";

export default function Settings() {
  const { workspace } = useShared();
  return (
    <AppLayout title="Settings">
      <PageHeader eyebrow={workspace!.name} title="Settings" />
      <WorkspaceNameForm
        key={workspace!.id}
        name={workspace!.name}
        method="put"
        action={`/w/${workspace!.id}/settings`}
        submitLabel="Save changes"
      />
    </AppLayout>
  );
}
