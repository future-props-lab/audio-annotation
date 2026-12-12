import { WorkshopUtilities } from "@fpl/theme/workshop-utilities";
import { lazy } from "react";
import { useStudioSession } from "@app/StudioAuthGate";
import { WorkshopShell } from "@fpl/core-ui/shell";
import { ResponsiveImage } from "@shared/ui/ResponsiveImage";
import "@fpl/core-ui/shell.css";
import "@fpl/controls/workshop-shell.css";
import { galgameSpeakerImportSource } from "@app/integrations/galgameSpeakerImport";
import { AmadeusPageProvider } from "@features/amadeus/PageProvider";
import { AUDIO_ANNOTATION_MODULE as annotation } from "@features/audio-annotation/module";
import { useAccountPermission } from "@platform/auth/AccountAccess";
import { useWorkshopNavigation, NavigationProtection, useNavigationGuardRegistration } from "@fpl/navigation";
import { ApplicationUpdate } from "./ApplicationUpdate";
import { ApplicationPage } from "@app/layout/ApplicationPage";

const Editor = lazy(annotation.pages.editor);
const Projects = lazy(annotation.pages.projects);
const ReadOnly = lazy(() =>
  import("@features/audio-annotation/ReadOnlyAnnotation").then((module) => ({
    default: module.ReadOnlyAnnotation,
  })),
);
const index = "/apps/audio-annotation";

function AnnotationEditor({
  projectId,
  onBack,
}: {
  projectId: string;
  onBack: () => void;
}) {
  const { me } = useStudioSession();
  const registerNavigationGuard = useNavigationGuardRegistration();
  return (
    <Editor
      projectId={projectId}
      accountId={me.user.id}
      onBack={onBack}
      registerNavigationGuard={registerNavigationGuard}
      speakerImportSource={galgameSpeakerImportSource}
    />
  );
}

function AnnotationContent() {
  const writable = useAccountPermission("content.write");
  const { route, navigate, go } = useWorkshopNavigation(annotation, "/v1/app/core?target=home");
  const open = (id: string) => {
    const path = annotation.pathFor("audio-annotation-editor", id);
    if (path) go(path);
  };
  if (route?.page === "audio-annotation-editor" && route.projectId)
    return (
      <>
        <ApplicationUpdate />
        {writable ? (
          <AnnotationEditor
            key={route.projectId}
            projectId={route.projectId}
            onBack={() => go(index)}
          />
        ) : (
          <ReadOnly
            key={route.projectId}
            utilities={<WorkshopUtilities />}
            projectId={route.projectId}
            onOpen={open}
            onBack={() => go(index)}
          />
        )}
      </>
    );
  return (
    <WorkshopShell
      BrandImage={ResponsiveImage}
      module={annotation}
      page="audio-annotation-projects"
      navigate={() => {}}
      onBack={() => navigate("apps")}
    >
      <ApplicationPage>
        <ApplicationUpdate />
        {writable ? (
          <Projects
            utilities={<WorkshopUtilities />}
            onOpen={open}
          />
        ) : (
          <ReadOnly
            utilities={<WorkshopUtilities />}
            onOpen={open}
            onBack={() => go(index)}
          />
        )}
      </ApplicationPage>
    </WorkshopShell>
  );
}

export default function AnnotationApplication() {
  const session = useStudioSession();
  return (
    <AmadeusPageProvider key={session.me.user.id} session={session}>
      <NavigationProtection>
        <ApplicationPage>
          <AnnotationContent />
        </ApplicationPage>
      </NavigationProtection>
    </AmadeusPageProvider>
  );
}
