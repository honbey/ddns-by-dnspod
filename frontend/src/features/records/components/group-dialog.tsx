import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Pencil, Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { createRecordGroup, deleteRecordGroup, renameRecordGroup } from '@/features/records/api'
import { handleServerError } from '@/lib/handle-server-error'
import { swallowReportedError } from '@/lib/query-client'
import { type Group } from '@/lib/types'
import { Button } from '@/components/ui/button'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  AlertDialogTrigger,
} from '@/components/ui/alert-dialog'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'

type GroupDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  domain: string
  accountId?: number
  groups: Group[]
  onChanged: () => Promise<unknown> | void
  onDeleted: (id: number) => void
}

/**
 * Manages DNSPod record groups for one domain.
 *
 * A Dialog rather than the side sheet every entity form uses: there is no page
 * of its own to edit, only a short list with inline renaming, which reads
 * better as a compact panel than as a full-height drawer.
 */
export function GroupDialog({
  open,
  onOpenChange,
  domain,
  accountId,
  groups,
  onChanged,
  onDeleted,
}: GroupDialogProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState('')
  const [editing, setEditing] = useState<Group | null>(null)
  const [editName, setEditName] = useState('')
  const [deleting, setDeleting] = useState<number | null>(null)

  // Clear the form and report success before refreshing: a failed background
  // refetch must not turn a completed write into an error or keep the dialog
  // in edit mode, which would make a retry trip over a duplicate name.
  const finish = () => {
    setDraft('')
    setEditName('')
    setEditing(null)
  }
  const refresh = () => Promise.resolve(onChanged()).catch(() => undefined)

  const create = useMutation({
    mutationFn: (value: string) => createRecordGroup(domain, value, accountId),
    onSuccess: async () => {
      finish()
      toast.success(t('records.groupCreated'))
      await refresh()
    },
    onError: (error: unknown) => handleServerError(error),
  })
  const rename = useMutation({
    mutationFn: ({ group, name }: { group: Group; name: string }) =>
      renameRecordGroup(domain, group.id, name, accountId),
    onSuccess: async () => {
      finish()
      toast.success(t('records.groupRenamed'))
      await refresh()
    },
    onError: (error: unknown) => handleServerError(error),
  })
  const remove = useMutation({
    mutationFn: (group: Group) => deleteRecordGroup(domain, group.id, accountId),
    onSuccess: async (_result, group) => {
      setDeleting(null)
      onDeleted(group.id)
      finish()
      toast.success(t('records.groupDeleted'))
      await refresh()
    },
    onError: (error: unknown) => handleServerError(error),
  })

  const cancelEdit = () => {
    setEditing(null)
    setEditName('')
  }

  const submit = () => {
    if (editing) {
      const value = editName.trim()
      if (!value) return
      void rename.mutateAsync({ group: editing, name: value }).catch(swallowReportedError)
      return
    }
    const value = draft.trim()
    if (!value) return
    void create.mutateAsync(value).catch(swallowReportedError)
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(value) => {
        if (!value) {
          setDraft('')
          setEditName('')
          setEditing(null)
          setDeleting(null)
        }
        onOpenChange(value)
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t('records.manageGroups')}</DialogTitle>
        </DialogHeader>

        <div className='max-h-64 space-y-1 overflow-y-auto'>
          {groups.length === 0 ? (
            <p className='text-muted-foreground text-sm'>{t('records.groupHint')}</p>
          ) : (
            groups.map((group) => (
              <div key={group.id} className='flex items-center gap-2 rounded-md border px-2 py-1.5'>
                {editing?.id === group.id ? (
                  <>
                    <Input
                      aria-label={t('records.groupName')}
                      value={editName}
                      maxLength={12}
                      autoFocus
                      onChange={(event) => setEditName(event.target.value)}
                      onKeyDown={(event) => {
                        if (event.key === 'Enter') submit()
                        if (event.key === 'Escape') cancelEdit()
                      }}
                    />
                    <Button
                      variant='ghost'
                      size='sm'
                      aria-label={t('common.cancel')}
                      onClick={cancelEdit}
                    >
                      {t('common.cancel')}
                    </Button>
                  </>
                ) : (
                  <span className='min-w-0 flex-1 truncate text-sm'>{group.name}</span>
                )}
                <Button
                  variant='ghost'
                  size='icon'
                  aria-label={t('records.renameGroup')}
                  disabled={editing !== null}
                  onClick={() => {
                    setEditing(group)
                    setEditName(group.name)
                  }}
                >
                  <Pencil />
                </Button>
                <AlertDialog
                  open={deleting === group.id}
                  onOpenChange={(value) => {
                    if (!value && !remove.isPending) setDeleting(null)
                  }}
                >
                  <AlertDialogTrigger asChild>
                    <Button
                      variant='ghost'
                      size='icon'
                      aria-label={t('records.deleteGroup')}
                      disabled={rename.isPending}
                    >
                      <Trash2 />
                    </Button>
                  </AlertDialogTrigger>
                  <AlertDialogContent>
                    <AlertDialogHeader>
                      <AlertDialogTitle>
                        {t('records.deleteGroupTitle', { name: group.name })}
                      </AlertDialogTitle>
                      <AlertDialogDescription>
                        {t('records.deleteGroupDescription')}
                      </AlertDialogDescription>
                    </AlertDialogHeader>
                    <AlertDialogFooter>
                      <AlertDialogCancel>{t('common.cancel')}</AlertDialogCancel>
                      <AlertDialogAction
                        className='bg-destructive text-destructive-foreground hover:bg-destructive/90'
                        disabled={remove.isPending}
                        onClick={(event) => {
                          // Keep the dialog open on failure so the delete can be retried.
                          event.preventDefault()
                          void remove.mutateAsync(group).catch(swallowReportedError)
                        }}
                      >
                        {t('common.delete')}
                      </AlertDialogAction>
                    </AlertDialogFooter>
                  </AlertDialogContent>
                </AlertDialog>
              </div>
            ))
          )}
        </div>

        <DialogFooter>
          <Input
            aria-label={t('records.groupName')}
            placeholder={t('records.groupName')}
            value={draft}
            maxLength={12}
            disabled={Boolean(editing)}
            onChange={(event) => setDraft(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') submit()
            }}
          />
          <Button
            size='sm'
            disabled={
              editing
                ? !editName.trim() || rename.isPending
                : !draft.trim() || create.isPending || remove.isPending
            }
            onClick={submit}
          >
            {editing ? t('common.save') : t('records.addGroup')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
