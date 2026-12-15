/**
 * 按固定上限分批并发执行任务。
 *
 * 用于文件批量操作：一次提交过多请求会压垮后端与浏览器连接池，
 * 因此按批串行、批内并发。
 *
 * @param items 待处理项，按原顺序处理
 * @param size 单批上限，非正数或非有限值退化为 1（串行）
 * @param run 单项处理函数，抛错会中断剩余批次并向上抛出
 */
export const runInBatches = async <T>(
    items: readonly T[],
    size: number,
    run: (item: T) => unknown
): Promise<void> => {
    const limit = Number.isFinite(size) && size >= 1 ? Math.floor(size) : 1
    for (let i = 0; i < items.length; i += limit) {
        await Promise.all(items.slice(i, i + limit).map(item => run(item)))
    }
}
