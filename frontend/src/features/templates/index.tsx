import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileText } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { swallowReportedError } from '@/lib/query-client'
import { type NotifyTemplate } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { AddIcon } from '@/components/icons/add-icon'
import { ErrorState } from '@/components/error-state'
import { ContentSection } from '@/features/settings/components/content-section'
import { createTemplate, deleteTemplate, listTemplates, updateTemplate } from './api'
import { TemplateDialog, type TemplateInput } from './components/template-dialog'
import { TemplatesTable } from './components/templates-table'
import { type TemplateRowActions } from './components/templates-columns'

/** The message bodies a task or certificate can choose when it binds a channel. */
export function TemplatesPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const templatesQuery = useQuery({ queryKey: ['templates'], queryFn: () => listTemplates() })
  const templates = templatesQuery.data ?? []

  const [editing, setEditing] = useState<NotifyTemplate | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [removing, setRemoving] = useState<NotifyTemplate | null>(null)

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['templates'] })

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: async ({ id, input }: { id?: number; input: TemplateInput }) =>
      id ? updateTemplate(id, input) : createTemplate(input),
    onSuccess: async () => {
      await invalidate()
      setDialogOpen(false)
      toast.success(t('templates.saved'))
    },
    onError: (error) => handleServerError(error, t('templates.saveFailed')),
  })

  const { mutateAsync: remove, isPending: removingPending } = useMutation({
    mutationFn: (template: NotifyTemplate) => deleteTemplate(template.id),
    onSuccess: async () => {
      await invalidate()
      setRemoving(null)
      toast.success(t('templates.removed'))
    },
    onError: (error) => handleServerError(error, t('templates.removeFailed')),
  })

  const actions = useMemo<TemplateRowActions>(
    () => ({
      onEdit: (template) => {
        setEditing(template)
        setDialogOpen(true)
      },
      onDelete: setRemoving,
    }),
    []
  )

  return (
    <>
      <ContentSection
        wide
        title={t('notifications.templatesTitle')}
        desc={t('templates.subtitle')}
        actions={
          <Button
            size='sm'
            onClick={() => {
              setEditing(null)
              setDialogOpen(true)
            }}
          >
            <AddIcon icon={FileText} />
            {t('templates.add')}
          </Button>
        }
      >
        {templatesQuery.isError ? (
          <ErrorState onRetry={() => void templatesQuery.refetch()} />
        ) : (
          <TemplatesTable data={templates} loading={templatesQuery.isPending} actions={actions} />
        )}
      </ContentSection>

      <TemplateDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        template={editing}
        saving={saving}
        onSubmit={async (input) => {
          try {
            await save({ id: editing?.id, input })
          } catch {
            // Keep the dialog open so what was typed can be retried.
          }
        }}
      />

      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        destructive
        isLoading={removingPending}
        title={t('common.deleteOne', { name: removing?.name ?? '' })}
        desc={t('templates.removeDescription')}
        confirmText={t('common.delete')}
        handleConfirm={() => {
          if (removing) void remove(removing).catch(swallowReportedError)
        }}
      />
    </>
  )
}
