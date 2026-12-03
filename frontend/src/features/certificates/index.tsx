import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { PowerOff } from 'lucide-react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import { listAccounts } from '@/features/accounts/api'
import {
  createCertificate,
  deleteCertificate,
  issueCertificate,
  listCertificates,
  type CertificateInput,
  updateCertificate,
} from '@/features/certificates/api'
import { handleServerError } from '@/lib/handle-server-error'
import { finishRemoval, submitAndKeepOpen } from '@/lib/dialogs'
import { swallowReportedError } from '@/lib/query-client'
import { deleteBounded, mapBounded } from '@/lib/lists'
import { acmeEnabled } from '@/lib/config'
import { type Certificate } from '@/lib/types'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { AddIcon } from '@/components/icons/add-icon'
import { CertificateIcon } from '@/components/icons/nav-icons'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ErrorState } from '@/components/error-state'
import { PageHeading } from '@/components/layout/page-heading'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { CertificateDialog } from './components/certificate-dialog'
import { type CertificateRowActions } from './components/certificates-columns'
import { CertificatesTable } from './components/certificates-table'

/**
 * How many issuance requests a bulk action fires at once.
 *
 * The runs themselves happen in the background on the server; this only keeps
 * the console from sending every request in the same instant.
 */
const ISSUE_CONCURRENCY = 4

/**
 * The certificates this deployment issues and keeps renewed.
 *
 * Everything here is about the files: they are written with the names certbot
 * uses, into a directory the TLS application on the other side mounts, so
 * nothing has to be copied by hand between a renewal and the thing that serves
 * it.
 */
export function Certificates() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const certificates = useQuery({
    queryKey: ['certificates'],
    queryFn: listCertificates,
    // An issuance runs in the background, so this list is the only place its
    // progress shows: while one is running, it is re-read until it settles.
    refetchInterval: (query) =>
      (query.state.data ?? []).some((cert) => cert.last_status === 'RUNNING') ? 2000 : false,
  })
  const accounts = useQuery({ queryKey: ['accounts'], queryFn: listAccounts })

  // What this deployment is allowed to do, from the runtime configuration the
  // bundle loaded before rendering: the buttons follow that instead of finding
  // out from a 503 the first time somebody presses one.
  const canIssue = acmeEnabled()

  const [editing, setEditing] = useState<Certificate | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [removing, setRemoving] = useState<Certificate[] | null>(null)

  const accountNames = useMemo(
    () => new Map((accounts.data ?? []).map((account) => [account.id, account.name])),
    [accounts.data]
  )

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['certificates'] })

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: async ({ id, input }: { id?: number; input: CertificateInput }) =>
      id ? updateCertificate(id, input) : createCertificate(input),
    onSuccess: async (cert) => {
      await invalidate()
      setDialogOpen(false)
      toast.success(
        t(cert.not_after ? 'certificates.savedRenew' : 'certificates.savedRequest', {
          name: cert.name,
        })
      )
    },
  })

  const { mutate: issue } = useMutation({
    mutationFn: (id: number) => issueCertificate(id),
    onSuccess: async (cert) => {
      await invalidate()
      toast.success(t('certificates.requesting', { name: cert.name }))
    },
    onError: (error) => handleServerError(error, t('certificates.requestFailed')),
  })

  const { mutateAsync: issueMany, isPending: issuing } = useMutation({
    mutationFn: async (ids: number[]) => {
      let started = 0
      let failed = 0
      let firstError: unknown
      await mapBounded(ids, ISSUE_CONCURRENCY, async (id) => {
        try {
          await issueCertificate(id)
          started += 1
        } catch (error) {
          failed += 1
          firstError ??= error
        }
      })
      return { started, failed, firstError }
    },
    onSuccess: async ({ started, failed, firstError }) => {
      await invalidate()
      // One summary rather than one toast per certificate; the server's own
      // wording still gets through for the first failure.
      if (started > 0) toast.success(t('certificates.requestStarted', { count: started }))
      if (failed > 0) handleServerError(firstError, t('certificates.requestFailed'))
    },
  })

  const { mutateAsync: remove, isPending: removingPending } = useMutation({
    mutationFn: async (certs: Certificate[]) => {
      return deleteBounded(certs, (cert) => deleteCertificate(cert.id))
    },
    onSuccess: ({ deleted, failed, firstError }) => {
      if (deleted === 0 && failed === 0) return
      if (failed === 0) toast.success(t('certificates.removed'))
      else if (deleted === 0) {
        if (firstError) handleServerError(firstError, t('common.removeFailed'))
        else toast.error(t('common.removeFailed'))
      } else {
        toast.warning(t('common.removedPartial', { deleted, failed }))
        if (firstError) handleServerError(firstError, t('common.removeFailed'))
      }
    },
    onSettled: () => finishRemoval(invalidate, () => setRemoving(null)),
  })

  // The switch in the list edits one field, so it takes the same route the
  // dialog does: a partial update, and the row is re-read from the answer.
  const { mutateAsync: toggleNotify } = useMutation({
    mutationFn: (cert: Certificate) =>
      updateCertificate(cert.id, { notify_on_issue: !cert.notify_on_issue }),
    onSuccess: async (cert) => {
      await invalidate()
      toast.success(
        t(cert.notify_on_issue ? 'certificates.notifyOn' : 'certificates.notifyOff', {
          name: cert.name,
        })
      )
    },
    onError: (error) => handleServerError(error, t('certificates.notifyFailed')),
  })

  const actions = useMemo<CertificateRowActions>(
    () => ({
      onIssue: (cert) => issue(cert.id),
      onEdit: (cert) => {
        setEditing(cert)
        setDialogOpen(true)
      },
      onToggleNotify: (cert) => toggleNotify(cert),
      onDelete: (cert) => setRemoving([cert]),
    }),
    [issue, toggleNotify]
  )

  return (
    <>
      <Header>
        <Search className='me-auto' />
        <ThemeSwitch />
        <ProfileDropdown />
      </Header>

      <Main fixed className='flex min-h-0 flex-1 flex-col gap-4'>
        <PageHeading
          title={t('nav.certificates')}
          subtitle={t('certificates.subtitle')}
          actions={
            <Button
              size='sm'
              onClick={() => {
                setEditing(null)
                setDialogOpen(true)
              }}
            >
              <AddIcon icon={CertificateIcon} plusPosition='top-left' />
              {t('certificates.add')}
            </Button>
          }
        />

        {!canIssue && (
          <Alert>
            <PowerOff />
            <AlertTitle>{t('certificates.managementOffTitle')}</AlertTitle>
            <AlertDescription>{t('certificates.managementOffDescription')}</AlertDescription>
          </Alert>
        )}

        {certificates.isError && !certificates.data ? (
          <ErrorState onRetry={() => void certificates.refetch()} />
        ) : (
          <CertificatesTable
            data={certificates.data ?? []}
            loading={certificates.isPending}
            actions={actions}
            accountNames={accountNames}
            canIssue={canIssue}
            issuing={issuing}
            onBulkIssue={(selected) => {
              const ids = selected
                .filter((cert) => cert.last_status !== 'RUNNING')
                .map((cert) => cert.id)
              // Issuing is already in flight for a running certificate, and the
              // server would answer 409; make the skipped rows visible instead.
              if (ids.length === 0) {
                toast.warning(t('certificates.nothingIssuable'))
                return
              }
              if (ids.length < selected.length) {
                toast.info(
                  t('certificates.bulkIssueSkipped', { count: selected.length - ids.length })
                )
              }
              void issueMany(ids).catch(swallowReportedError)
            }}
            onBulkDelete={(selected) => {
              const targets = selected.filter((cert) => cert.last_status !== 'RUNNING')
              // The server answers 409 for an issuing certificate, so it is
              // filtered here - but silently dropping a whole selection or
              // part of one would leave the user guessing why nothing went.
              if (targets.length === 0) {
                toast.warning(t('certificates.nothingDeletable'))
                return
              }
              if (targets.length < selected.length) {
                toast.info(
                  t('certificates.bulkDeleteSkipped', { count: selected.length - targets.length })
                )
              }
              setRemoving(targets)
            }}
          />
        )}
      </Main>

      <CertificateDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        certificate={editing}
        saving={saving}
        canIssue={canIssue}
        onSubmit={(input) => submitAndKeepOpen(() => save({ id: editing?.id, input }))}
      />

      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        destructive
        isLoading={removingPending}
        title={
          removing?.length === 1
            ? t('common.deleteOne', { name: removing[0]?.name ?? '' })
            : t('certificates.removeMany', { count: removing?.length ?? 0 })
        }
        desc={t('certificates.removeDescription')}
        confirmText={t('common.delete')}
        handleConfirm={() => void remove(removing ?? []).catch(swallowReportedError)}
      />
    </>
  )
}
