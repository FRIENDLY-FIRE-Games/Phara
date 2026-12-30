"""Pure source guard, no PostgreSQL, Docker, credentials or runtime import."""
import ast, pathlib, unittest
ROOT=pathlib.Path(__file__).parent

def constants(path):
    tree=ast.parse(path.read_text(encoding='utf-8'));out={}
    for node in tree.body:
        if isinstance(node,ast.Assign) and isinstance(node.targets[0],ast.Name):
            try:out[node.targets[0].id]=ast.literal_eval(node.value)
            except (ValueError,TypeError):pass
    return tree,out

class RegisteredRecovery(unittest.TestCase):
    def test_exact_pins_and_fixed_restore_contract(self):
        tree,c=constants(ROOT/'workspace-local-backup.py')
        fn=next(x for x in tree.body if isinstance(x,ast.FunctionDef) and x.name=='m071_pins')
        ns={};exec(compile(ast.Module(body=[fn],type_ignores=[]),'<fixed-pin>','exec'),ns)
        ns['VOICE_M069_CATALOG_PIN']=c['VOICE_M069_CATALOG_PIN']
        self.assertEqual(ns['m071_pins'](),{'schema':71,'voice':'205c8fad7f4e5b34cd9db15911d817f8f464af6f990500f408a7233488b9cfd3','presence':'86adf2faa62555a77d7671dc7d62b05257359ac11ce77529dd49b7be2ec24675','board':'41b8456c2aae0b83e1e65890efe65ad17fa8ef192039af5d8bb1cafce3621b01'})
        self.assertNotIn('M071_PIN_FILE',c)
        self.assertIn('REVOKE ALL ON TABLE public.phara_board_references FROM PUBLIC;',c['M071_BOARD_RESTORE'])
        self.assertIn("AND c.relacl=acldefault('r',c.relowner)",c['M071_BOARD_RESTORE'])
        self.assertIn("phase='retired'",c['M071_RETIRE'])
        self.assertEqual(len(c['M071_VOLATILE']),3);self.assertEqual(len(c['M071_DURABLE']),25)
        _,old=constants(ROOT/'workspace-voice-m069-review-backup.py')
        self.assertEqual(c['VOICE_M069_RESTORE'],old['VOICE_M069_RESTORE'])

if __name__=='__main__':unittest.main()
