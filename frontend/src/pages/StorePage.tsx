import { SysStoreSection } from '../components/sysstore/SysStoreSection'

/**
 * 软件商店(v0.10 起只留系统软件;Docker 应用商店迁至 /docker 的「应用商店」tab)
 */
export default function StorePage() {
  return (
    <div className="space-y-4">
      <header>
        <h1 className="text-xl font-semibold tracking-tight text-slate-900">软件商店</h1>
      </header>

      <SysStoreSection />
    </div>
  )
}
