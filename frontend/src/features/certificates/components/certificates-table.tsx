import { useState } from 'react'
import {
  type SortingState,
  type VisibilityState,
  getCoreRowModel,
  getFacetedRowModel,
  getFacetedUniqueValues,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { Play, Trash2 } from 'lucide-react'
import { type Certificate } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  DataTableBulkActions,
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
  type FacetedOption,
} from '@/components/data-table'
import { useTranslation } from 'react-i18next'
import { useCertificatesColumns, type CertificateRowActions } from './certificates-columns'

type CertificatesTableProps = {
  data: Certificate[]
  loading: boolean
  actions: CertificateRowActions
  accountNames: Map<number, string>
  /** False while this deployment has issuance switched off. */
  canIssue: boolean
  /** True while a bulk issuance request is in flight. */
  issuing: boolean
  onBulkIssue: (certs: Certificate[]) => void
  onBulkDelete: (certs: Certificate[]) => void
}

/** The certificates this deployment issues and keeps renewed. */
export function CertificatesTable({
  data,
  loading,
  actions,
  accountNames,
  canIssue,
  issuing,
  onBulkIssue,
  onBulkDelete,
}: CertificatesTableProps) {
  const [rowSelection, setRowSelection] = useState({})
  const [sorting, setSorting] = useState<SortingState>([{ id: 'name', desc: false }])
  // The key type is worth seeing when it matters and worth hiding otherwise:
  // it is the one column that never answers a question about a running system.
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({
    key_type: false,
  })
  const [globalFilter, setGlobalFilter] = useState('')

  const { t } = useTranslation()
  const columns = useCertificatesColumns(actions, accountNames, canIssue)
  // RUNNING is the one worth filtering for: it answers "is something being
  // issued right now", which is what a page left open is waiting on.
  const resultOptions: FacetedOption[] = [
    { label: t('common.resultOk'), value: 'OK' },
    { label: t('common.resultFail'), value: 'FAIL' },
    { label: t('common.statusRunning'), value: 'RUNNING' },
  ]
  const table = useReactTable({
    data,
    columns,
    // Keyed by id so the two-second refetch during issuance does not re-key every row.
    getRowId: (row) => String(row.id),
    state: { sorting, columnVisibility, globalFilter, rowSelection },
    enableRowSelection: true,
    onRowSelectionChange: setRowSelection,
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    onGlobalFilterChange: setGlobalFilter,
    globalFilterFn: (row, _columnId, filterValue) => {
      const needle = String(filterValue).toLowerCase()
      const cert = row.original
      return [cert.name, ...cert.domains, cert.last_message]
        .join(' ')
        .toLowerCase()
        .includes(needle)
    },
    getCoreRowModel: getCoreRowModel(),
    getFacetedRowModel: getFacetedRowModel(),
    getFacetedUniqueValues: getFacetedUniqueValues(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  const selectedRows = table.getFilteredSelectedRowModel().rows
  // A running certificate can be selected for deletion, but issuing it again
  // would only answer with a conflict; the button follows what it can start.
  const issuableSelected = selectedRows.filter((row) => row.original.last_status !== 'RUNNING')

  return (
    <div
      className={cn('max-sm:has-[div[role="toolbar"]]:mb-16', 'flex min-h-0 flex-1 flex-col gap-4')}
    >
      <DataTableToolbar
        table={table}
        searchPlaceholder={t('table.filter')}
        filters={[{ columnId: 'last_status', title: t('ui.lastRun'), options: resultOptions }]}
      />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('certificates.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
      <DataTableBulkActions table={table} entityName={t('entity.certificate')}>
        <Button
          variant='outline'
          size='sm'
          disabled={!canIssue || issuing || issuableSelected.length === 0}
          onClick={() => onBulkIssue(selectedRows.map((row) => row.original))}
        >
          <Play />
          {t('certificates.requestSelected')}
        </Button>
        <Button
          variant='destructive'
          size='sm'
          onClick={() => onBulkDelete(selectedRows.map((row) => row.original))}
        >
          <Trash2 />
          {t('common.delete')}
        </Button>
      </DataTableBulkActions>
    </div>
  )
}
