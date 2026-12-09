import { ApplicationUpdateNotice } from "@fpl/core-ui";
import { recoverPage } from "@app/recovery";
export function ApplicationUpdate() {
  return (
    <ApplicationUpdateNotice
      application="dsh-audio-annotation"
      onRefresh={() => recoverPage()}
    />
  );
}
