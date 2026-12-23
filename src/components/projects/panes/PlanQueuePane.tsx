import { SettingsSection } from '@/components/preferences/SettingsSection'
import { InlineField } from '@/components/preferences/InlineField'
import { Switch } from '@/components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { useProjects, useUpdateProjectSettings } from '@/services/projects'
import type { ProjectPlanQueueSettings } from '@/types/projects'
import { modelOptions } from '@/types/preferences'

/** Select value for "no default model" (`default_model: null`). */
const JEAN_DEFAULT_MODEL = 'jean-default'

const DEFAULT_SETTINGS: ProjectPlanQueueSettings = {
  enabled: false,
  default_model: null,
  fix_findings: false,
}

export function PlanQueuePane({ projectId }: { projectId: string }) {
  const { data: projects = [] } = useProjects()
  const project = projects.find(p => p.id === projectId)
  const updateSettings = useUpdateProjectSettings()

  if (project?.is_folder) {
    return (
      <p className="text-sm text-muted-foreground">
        Folders have no plan queue.
      </p>
    )
  }

  const settings = project?.plan_queue_settings ?? DEFAULT_SETTINGS
  // Always send the whole struct: the backend replaces the stored value.
  const save = (patch: Partial<ProjectPlanQueueSettings>) =>
    updateSettings.mutate({
      projectId,
      planQueueSettings: { ...settings, ...patch },
    })
  const model = settings.default_model ?? null
  const modelIsCustom =
    model !== null && !modelOptions.some(o => o.value === model)

  return (
    <div className="space-y-10">
      <SettingsSection
        title="Plan queue"
        description="Runs the plans in each worktree's .jean/plans/ folder one by one."
      >
        <InlineField
          label="Run plan queue"
          description="Runs .jean/plans/*.md of each worktree in new full-access sessions. Keep .jean/ out of git."
          htmlFor="project-plan-queue-enabled"
        >
          <Switch
            id="project-plan-queue-enabled"
            checked={settings.enabled}
            onCheckedChange={enabled => save({ enabled })}
            disabled={updateSettings.isPending}
          />
        </InlineField>

        <InlineField
          label="Default model"
          description="For plans with no <!-- model: --> pin"
          htmlFor="project-plan-queue-model"
        >
          <Select
            value={model ?? JEAN_DEFAULT_MODEL}
            onValueChange={value =>
              save({
                default_model: value === JEAN_DEFAULT_MODEL ? null : value,
              })
            }
            disabled={updateSettings.isPending}
          >
            <SelectTrigger
              id="project-plan-queue-model"
              className="w-full min-w-0 flex-1"
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={JEAN_DEFAULT_MODEL}>Jean default</SelectItem>
              {modelOptions.map(option => (
                <SelectItem key={option.value} value={option.value}>
                  {option.label}
                </SelectItem>
              ))}
              {modelIsCustom && <SelectItem value={model}>{model}</SelectItem>}
            </SelectContent>
          </Select>
        </InlineField>

        <InlineField
          label="Review and fix findings"
          description="A separate session triages the findings of each plan and applies one fix round."
          htmlFor="project-plan-queue-fix-findings"
        >
          <Switch
            id="project-plan-queue-fix-findings"
            checked={settings.fix_findings ?? false}
            onCheckedChange={fix_findings => save({ fix_findings })}
            disabled={updateSettings.isPending}
          />
        </InlineField>
      </SettingsSection>
    </div>
  )
}
