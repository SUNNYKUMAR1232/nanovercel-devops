import { tableLoader } from './tableLoader'
import { useEffect, useState } from 'react';
import { Card, Input, Table } from 'antd';
import type { TableProps } from 'antd';
import { SearchOutlined } from '@ant-design/icons';

interface DataTableProps<T extends object> {
  dataSource: T[];
  columns: TableProps<T>['columns'];
  rowKey: string;
  loading?: boolean;
  searchPlaceholder?: string;
  filterFn?: (item: T, query: string) => boolean;
  emptyText?: string;
}

export function DataTable<T extends object>({
  dataSource,
  columns,
  rowKey,
  loading,
  searchPlaceholder = 'Search...',
  filterFn,
  emptyText = 'No data',
}: DataTableProps<T>) {
  const [search, setSearch] = useState('');
  const [debounced, setDebounced] = useState('');

  useEffect(() => {
    const t = setTimeout(() => setDebounced(search), 250);
    return () => clearTimeout(t);
  }, [search]);

  const filtered = filterFn && debounced
    ? dataSource.filter((item) => filterFn(item, debounced.toLowerCase()))
    : dataSource;

  return (
    <Card
      extra={
        filterFn && (
          <Input
            placeholder={searchPlaceholder}
            prefix={<SearchOutlined />}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            allowClear
            style={{ width: 240 }}
          />
        )
      }
    >
      <Table<T>
        rowKey={rowKey}
        dataSource={filtered}
        columns={columns}
        loading={tableLoader(loading)}
        scroll={{ x: 'max-content' }}
        pagination={{ pageSize: 10, showSizeChanger: true }}
        locale={{ emptyText }}
      />
    </Card>
  );
}
