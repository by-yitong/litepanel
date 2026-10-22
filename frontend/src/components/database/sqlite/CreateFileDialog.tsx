import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { sqliteApi, sqliteQk } from '../../../api/database-sqlite'
import { Button } from '../../ui/Button'
import { Dialog } from '../../ui/Dialog'
import { TextField } from '../../ui/Field'
import { useToast } from '../../ui/Toast'

export interface SqliteCreateFileDialogProps {
  open: boolean
  onClose: () => void
}

/** 新建 SQLite 数据库文件对话框(名称白名单 ^[A-Za-z0-9_]+$ 与后端一致) */
export function SqliteCreateFileDialog({ open, onClose }: SqliteCreateFileDialogProps) {
  const queryClient = useQueryClient()
  const { toast } = useToast()

  const [name, setName] = useState('')
  const [error, setError] = useState<string | null>(null)

  useEffect(() => {
    if (!open) return
    setName('')
    setError(null)
  }, [open])

  const createMutation = useMutation({
    mutationFn: () => sqliteApi.createFile({ name: name.trim() }),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: sqliteQk.files })
      onClose()
    },
    onError: (err) => toast(err instanceof Error ? err.message : '创建失败,请重试', 'error'),
  })

  const submit = () => {
    if (!/^[A-Za-z0-9_]+$/.test(name.trim())) {
      setError('名称仅支持字母、数字与下划线')
      return
    }
    setError(null)
    createMutation.mutate()
  }

  return (
    <Dialog
      open={open}
      title="新建数据库"
      description="创建 SQLite 数据库文件,创建后可在控制台内建表"
      onClose={onClose}
    >
      <div className="space-y-4">
        <TextField
          label="数据库名"
          name="sqlite-create-name"
          placeholder="如:blog"
          value={name}
          error={error ?? undefined}
          spellCheck={false}
          className="font-mono text-xs"
          hint="仅支持字母、数字与下划线,将创建对应的 .db 文件"
          onChange={(e) => setName(e.target.value)}
        />
        <div className="flex justify-end gap-2 pt-4">
          <Button variant="secondary" onClick={onClose} disabled={createMutation.isPending}>
            取消
          </Button>
          <Button variant="primary" loading={createMutation.isPending} onClick={submit}>
            创建数据库
          </Button>
        </div>
      </div>
    </Dialog>
  )
}
