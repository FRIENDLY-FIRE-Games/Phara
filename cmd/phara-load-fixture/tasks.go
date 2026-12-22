package main

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func seedTasks(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO phara_task_spaces(space_id,code,last_number)
		SELECT id,'LOAD' || id,2000 FROM phara_spaces;
		INSERT INTO phara_task_statuses(space_id,name,position,is_start,is_completed)
		SELECT s.space_id,p.name,p.position,p.position=1,p.position=4 FROM phara_task_spaces s
		CROSS JOIN (VALUES ('Новая',1),('В работе',2),('На проверке',3),('Готова',4)) p(name,position);
		INSERT INTO phara_tasks(id,space_id,number,status_id,title,kind,parent_id,archived,assignee_id,description,author_id) OVERRIDING SYSTEM VALUE
		SELECT d.id,d.space_id,(d.id-1)%2000+1,st.id,'Карточка нагрузки ' || lpad(d.id::text,5,'0'),
			CASE (d.id-1)%10 WHEN 0 THEN 'epic' WHEN 2 THEN 'subtask' ELSE 'task' END,
			CASE (d.id-1)%10 WHEN 1 THEN d.id-1 WHEN 2 THEN d.id-1 END,
			d.id%10=9,CASE WHEN d.id%4=0 THEN 2+d.id%25 END,'Контрольная карточка смешанной нагрузки',1
		FROM phara_documents d JOIN phara_task_statuses st ON st.space_id=d.space_id AND st.position=1+(d.id-1)%4;
		SELECT setval(pg_get_serial_sequence('phara_tasks','id'),(SELECT max(id) FROM phara_tasks));
		INSERT INTO phara_task_versions(task_id,version,title,status_id,status,author_id,created_at)
		SELECT t.id,t.version,t.title,t.status_id,st.name,1,now() FROM phara_tasks t
		JOIN phara_task_statuses st ON st.space_id=t.space_id AND st.id=t.status_id;
		INSERT INTO phara_task_documents(space_id,task_id,document_id)
		SELECT space_id,id,id FROM phara_tasks WHERE id%5=0;
		INSERT INTO phara_task_fields(space_id,kind,name,position,required,hidden,archived,deadline,value_type)
		SELECT space_id,'task','Срок',1,false,false,false,true,'date' FROM phara_task_spaces
		UNION ALL SELECT space_id,'task','Релиз',2,false,false,false,false,'text' FROM phara_task_spaces;
		INSERT INTO phara_task_date_values(task_id,field_id,value)
		SELECT t.id,f.id,CURRENT_DATE+3 FROM phara_tasks t JOIN phara_task_fields f USING (space_id,kind)
		WHERE t.id%3=0 AND f.value_type='date';
		INSERT INTO phara_task_text_values(task_id,field_id,value)
		SELECT t.id,f.id,'Релиз ' || t.number FROM phara_tasks t JOIN phara_task_fields f USING (space_id,kind)
		WHERE t.id%3=0 AND f.value_type='text';`)
	return err
}
