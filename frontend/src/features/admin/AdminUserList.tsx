import { useUiMode } from '../../lib/uiMode'
import { Ui2AdminUsers } from '../../ui2/admin/Ui2AdminUsers'
import { AdminShell } from './AdminShell'
import { AdminUserSettings } from './AdminUserSettings'
import { useAdminActions } from './useAdminActions'
import { useAdminUsers } from './useAdminUsers'

type StatusFilter = 'active' | 'all'

// AdminUserList is a pure dispatcher: only useUiMode() lives here. All
// Glass hooks live in ClassicAdminUserList so the hook count is stable
// across mode changes.
export default function AdminUserList() {
  const ui2 = useUiMode() === 'ui2'
  if (ui2) return <Ui2AdminUsers />
  return <ClassicAdminUserList />
}

function ClassicAdminUserList() {
  const { users, regions, includeHidden, setIncludeHidden, loading, err, load, regionLabel } = useAdminUsers()
  const status: StatusFilter = includeHidden ? 'all' : 'active'
  const setStatus = (next: StatusFilter) => setIncludeHidden(next === 'all')

  const { caller, busy, runAction, toggleFeature, setUiMode } = useAdminActions(load)
  const isSuper = caller?.role === 'superadmin'

  return (
    <AdminShell>
      <div style={{ marginBottom: 16 }}>
        <h1 style={{ fontSize: 22, fontWeight: 600 }}>
          Users {isSuper ? '— all regions' : caller?.region ? `— ${regionLabel(caller.region)}` : ''}
        </h1>
      </div>
      {err && <div className="alert-danger">{err}</div>}
      {loading && users.length === 0 ? (
        <div style={{ padding: 32, textAlign: 'center' }}><span className="spinner" /></div>
      ) : (
        <AdminUserSettings users={users} regions={regions} caller={caller} busy={busy}
          includeHidden={status === 'all'} onIncludeHidden={next => setStatus(next ? 'all' : 'active')}
          runAction={runAction} onFeature={toggleFeature} onUiMode={setUiMode} />
      )}
    </AdminShell>
  )
}
